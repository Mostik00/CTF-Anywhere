// Each process runs in a disposable container with NET_ADMIN only.
// The ingress shares the link's PID namespace solely for the interface move.
package main

import (
	"bufio"
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/Mostik00/CTF-Anywhere/internal/labnet"
)

const admin = "/run/admin"
const lease = "/access/lease"

func run(input, name string, args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = strings.NewReader(input)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		log.Fatalf("%s failed: %v", name, err)
	}
	return strings.TrimSpace(string(out))
}

func listen(path string, events chan<- net.Conn) {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		log.Fatal(err)
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		log.Fatal(err)
	}
	// Only the portal mounts /access (read-only). Admin stays on local tmpfs.
	if path == lease {
		if err := os.Chmod(path, 0666); err != nil {
			log.Fatal(err)
		}
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				log.Fatal(err)
			}
			events <- c
		}
	}()
}

func (g *gateway) handle(c net.Conn) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(time.Second))
	line, err := bufio.NewReader(io.LimitReader(c, 256)).ReadString('\n')
	if err != nil {
		return
	}
	args := strings.Fields(line)
	if c.LocalAddr().String() == admin {
		fmt.Fprintln(c, g.admin(args))
		return
	}
	// No key registration or network configuration via the portal socket.
	if len(args) != 4 {
		return
	}
	owner, err := hex.DecodeString(args[0])
	if args[0] != "-" && (err != nil || len(owner) != 32) {
		return
	}
	if _, err := strconv.ParseUint(args[1], 10, 64); err != nil {
		return
	}
	sent, err := strconv.ParseInt(args[3], 10, 64)
	now := time.Now()
	age := now.Sub(time.UnixMilli(sent))
	if err != nil || age < 0 || age > time.Second || (args[2] != "0" && args[2] != "1") {
		return
	}
	g.heartbeat(args[0], args[1], args[2] == "1", now)
}

func link(team, pool string) {
	cfg, err := labnet.ForTeam(pool, team)
	if err != nil {
		log.Fatal(err)
	}
	p := policy{cfg}
	g := gateway{policy: p, run: run}
	run(p.rules(), "nft", "-f", "-")
	run("", "ip", "tuntap", "add", "dev", "lab0", "mode", "tap", "user", "65532")
	run("", "ip", "addr", "add", "10.0.2.10/24", "dev", "lab0")
	run("", "ip", "link", "set", "lab0", "up")
	deadline := time.Now().Add(60 * time.Second)
	for {
		if _, err := net.InterfaceByName("wg0"); err == nil {
			break
		}
		if time.Now().After(deadline) {
			log.Fatal("missing WireGuard transport")
		}
		time.Sleep(100 * time.Millisecond)
	}
	key := run("", "wg", "genkey")
	run(key+"\n", "wg", "set", "wg0", "listen-port", "51820", "private-key", "/dev/stdin")
	g.server = run("", "wg", "show", "wg0", "public-key")
	run("", "ip", "link", "set", "wg0", "mtu", "1380", "up")
	for _, addr := range p.Clients {
		run("", "ip", "route", "add", addr+"/32", "dev", "wg0")
	}
	dhcp := exec.Command("dnsmasq", "--no-daemon", "--conf-file=/dev/null", "--pid-file=", "--port=0",
		"--log-facility=-", "--interface=lab0", "--bind-interfaces", "--dhcp-range=10.0.2.0,static,255.255.255.0,1h",
		"--dhcp-authoritative", "--dhcp-host=52:54:00:12:34:56,10.0.2.15", "--dhcp-option=3", "--dhcp-option=6",
		"--dhcp-broadcast", "--no-ping", "--leasefile-ro")
	dhcp.Stderr = os.Stderr
	if err := dhcp.Start(); err != nil {
		log.Fatal(err)
	}
	go func() { log.Fatal("DHCP exited: ", dhcp.Wait()) }()
	events := make(chan net.Conn)
	listen(lease, events)
	listen(admin, events)
	log.Printf("%s gateway ready for %s, awaiting authorization", team, p.Target)
	for c := range events {
		g.handle(c)
	}
}

func main() {
	args := os.Args[1:]
	if len(args) == 1 && args[0] == "ingress" {
		// The encrypted UDP socket stays in this namespace. No bridge, veth
		// or default route is added to the lab's private namespace.
		run("", "ip", "link", "add", "wg0", "type", "wireguard")
		run("", "ip", "link", "set", "wg0", "netns", "1")
		if err := os.WriteFile("/run/ready", nil, 0600); err != nil {
			log.Fatal(err)
		}
		for {
			time.Sleep(time.Hour)
		}
	}
	if len(args) == 3 && args[0] == "link" {
		link(args[1], args[2])
		return
	}
	if len(args) == 0 {
		log.Fatal("expected status, register or revoke")
	}
	for _, arg := range args {
		if strings.ContainsAny(arg, " \t\r\n") {
			log.Fatal("invalid argument")
		}
	}
	c, err := net.DialTimeout("unix", admin, time.Second)
	if err != nil {
		log.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(3 * time.Second))
	fmt.Fprintln(c, strings.Join(args, " "))
	out, err := io.ReadAll(io.LimitReader(c, 512))
	if err != nil || len(out) == 0 {
		log.Fatal("gateway unavailable")
	}
	fmt.Print(string(out))
	if strings.HasPrefix(string(out), "error:") {
		os.Exit(1)
	}
}
