package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"time"

	"github.com/Mostik00/CTF-Anywhere/internal/guest"
)

// One supervisor per slot. A lost portal lease powers the disposable guest off.
type machine struct {
	sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}
	lease  time.Time
	state  string
}

func clearConsoles() {
	_ = os.Remove("/links/serial")
	_ = os.Remove("/links/display")
}

func (m *machine) stop() {
	if m.cancel != nil {
		m.cancel()
		<-m.done
		m.cancel = nil
	}
	clearConsoles()
	m.state = "stopped"
}

func (m *machine) launch(ctx context.Context, done chan struct{}, kind, sha string, resources guest.Resources) {
	state := "failed"
	defer func() {
		close(done)
		m.Lock()
		defer m.Unlock()
		if m.done == done && m.cancel != nil {
			m.state = state
			m.cancel = nil
			clearConsoles()
		}
	}()
	path := "/media/" + sha
	f, e := os.Open(path)
	if e != nil {
		return
	}
	defer f.Close()
	h := sha256.New()
	buf := make([]byte, 128<<10)
	for ctx.Err() == nil {
		n, err := f.Read(buf)
		h.Write(buf[:n])
		if err == io.EOF {
			break
		}
		if err != nil {
			return
		}
	}
	if ctx.Err() != nil || hex.EncodeToString(h.Sum(nil)) != sha {
		return
	}
	args := []string{
		"-no-user-config", "-nodefaults", "-machine", "pc,accel=tcg", "-m", strconv.Itoa(resources.RAM), "-smp", strconv.Itoa(resources.CPU),
		"-no-reboot", "-display", "none", "-vga", "std", "-monitor", "none",
		"-vnc", "unix:/links/display",
		"-device", "usb-ehci", "-device", "usb-tablet",
		"-serial", "unix:/links/serial,server=on,wait=off",
		// A direct link to this team's TAP. The link service provides a fixed
		// lease for this MAC without advertising a gateway or DNS server.
		"-netdev", "tap,id=team,ifname=lab0,script=no,downscript=no,vhost=off",
		"-device", "e1000,netdev=team,mac=52:54:00:12:34:56",
	}
	if kind == "iso" {
		args = append(args, "-drive", "file="+path+",format=raw,media=cdrom,readonly=on", "-boot", "d")
	} else {
		args = append(args, "-drive", "file="+path+",format="+kind+",if=ide,snapshot=on", "-boot", "c")
	}
	cmd := exec.CommandContext(ctx, "qemu-system-x86_64", args...)
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		log.Print("QEMU failed to start")
		return
	}
	if cmd.Wait() == nil {
		state = "stopped"
	}
}

func (m *machine) control(w http.ResponseWriter, r *http.Request) {
	m.Lock()
	defer m.Unlock()
	q := r.URL.Query()
	switch r.URL.Path {
	case "/shutdown":
		m.stop()
	case "/boot", "/reset", "/check":
		cpu, cpuErr := strconv.Atoi(q.Get("cpu"))
		ram, ramErr := strconv.Atoi(q.Get("ram"))
		resources := guest.Resources{CPU: cpu, RAM: ram}
		if cpuErr != nil || ramErr != nil || !resources.Fits(guest.WorkerLimit()) {
			http.Error(w, "Invalid guest resources", 400)
			return
		}
		if r.URL.Path == "/check" {
			if m.cancel != nil {
				http.Error(w, "Power off the VM first", 409)
				return
			}
			fmt.Fprint(w, "ready")
			return
		}
		kind, sha := q.Get("kind"), q.Get("sha")
		if _, err := hex.DecodeString(sha); err != nil || len(sha) != 64 || (kind != "iso" && kind != "raw" && kind != "qcow2") {
			http.Error(w, "Invalid media", 400)
			return
		}
		if m.cancel == nil || r.URL.Path == "/reset" {
			m.stop()
			ctx, cancel := context.WithCancel(context.Background())
			m.cancel = cancel
			m.done = make(chan struct{})
			m.state = "verifying"
			go m.launch(ctx, m.done, kind, sha, resources)
		}
		m.lease = time.Now().Add(15 * time.Second)
	case "/lease":
		m.lease = time.Now().Add(15 * time.Second)
	case "/state":
	default:
		http.NotFound(w, r)
		return
	}
	if m.cancel != nil {
		_, serialErr := os.Stat("/links/serial")
		_, displayErr := os.Stat("/links/display")
		if serialErr == nil && displayErr == nil {
			m.state = "powered on"
		}
	}
	fmt.Fprint(w, m.state)
}

func runVM() {
	m := &machine{}
	m.stop()
	go func() {
		for {
			time.Sleep(time.Second)
			m.Lock()
			if m.cancel != nil && time.Now().After(m.lease) {
				m.stop()
			}
			m.Unlock()
		}
	}()
	s := http.Server{Handler: http.HandlerFunc(m.control), ReadTimeout: 3 * time.Second, WriteTimeout: 3 * time.Second}
	log.Fatal(s.Serve(listen("/links/control")))
}
