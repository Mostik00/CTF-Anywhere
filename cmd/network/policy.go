package main

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"github.com/Mostik00/CTF-Anywhere/internal/labnet"
)

type policy struct{ labnet.Addresses }

func validPeer(s string) bool {
	b, err := base64.StdEncoding.Strict().DecodeString(s)
	if err != nil || len(b) != 32 || b[31]&128 != 0 || base64.StdEncoding.EncodeToString(b) != s {
		return false
	}
	curve := ecdh.X25519()
	pub, err := curve.NewPublicKey(b)
	if err != nil {
		return false
	}
	private, err := curve.GenerateKey(rand.Reader)
	if err != nil {
		return false
	}
	_, err = private.ECDH(pub)
	return err == nil
}

// Only the exact translated destination may traverse the link. The timeout
// applies in both directions, including packets in existing connections.
func (p policy) rules() string {
	return fmt.Sprintf(`table inet ctfa {
  set active {
    type ipv4_addr
    flags timeout
    timeout 3s
  }
  chain input {
    type filter hook input priority filter; policy drop;
    iifname "lo" accept
    iifname "lab0" meta nfproto ipv4 udp sport 68 udp dport 67 accept
  }
  chain output {
    type filter hook output priority filter; policy drop;
    oifname "lo" accept
    oifname "lab0" meta nfproto ipv4 udp sport 67 udp dport 68 accept
  }
  chain pre {
    type nat hook prerouting priority dstnat; policy accept;
    iifname "wg0" ip daddr %[1]s tcp dport 80 dnat ip to 10.0.2.15
    iifname "wg0" ip daddr %[1]s icmp type echo-request dnat ip to 10.0.2.15
  }
  chain forward {
    type filter hook forward priority filter; policy drop;
    ct state invalid drop
    iifname "wg0" oifname "lab0" ip saddr @active ip daddr 10.0.2.15 ct original ip daddr %[1]s ct status dnat ct direction original tcp dport 80 accept
    iifname "wg0" oifname "lab0" ip saddr @active ip daddr 10.0.2.15 ct original ip daddr %[1]s ct status dnat ct direction original icmp type echo-request accept
    iifname "lab0" oifname "wg0" ip saddr 10.0.2.15 ip daddr @active ct direction reply ct status dnat ct state established accept
  }
  chain post {
    type nat hook postrouting priority srcnat; policy accept;
    oifname "lab0" ip daddr 10.0.2.15 ct status dnat snat ip to 10.0.2.10
  }
}
`, p.Target)
}

type gateway struct {
	policy
	server       string
	peers        [3]string
	owner, epoch string
	last         time.Time
	run          func(string, string, ...string) string
}

func (g *gateway) block() {
	g.run("flush set inet ctfa active\n", "nft", "-f", "-")
	// Only this team's network namespace is visible here.
	g.run("", "conntrack", "-F")
	g.last = time.Time{}
}

func (g *gateway) forget(i int) {
	if g.peers[i] != "" {
		g.run("", "wg", "set", "wg0", "peer", g.peers[i], "remove")
		g.peers[i] = ""
	}
}

func (g *gateway) heartbeat(owner, epoch string, open bool, now time.Time) {
	// Never reuse a flow after a reset, missed lease or membership change.
	if owner != g.owner || epoch != g.epoch || !g.last.IsZero() && (!open || now.Sub(g.last) >= 3*time.Second) {
		g.block()
	}
	if owner != g.owner {
		for i := range g.peers {
			g.forget(i)
		}
	}
	g.owner, g.epoch = owner, epoch
	if !open || owner == "-" {
		return
	}
	active := []string{}
	for i, k := range g.peers {
		if k != "" {
			active = append(active, g.Clients[i])
		}
	}
	if len(active) == 0 {
		return
	}
	// One atomic nft transaction. A stopped or frozen worker cannot renew it.
	g.run("flush set inet ctfa active\nadd element inet ctfa active { "+strings.Join(active, ", ")+" }\n", "nft", "-f", "-")
	g.last = now
}

func (g *gateway) admin(args []string) string {
	if len(args) == 1 && args[0] == "status" {
		return fmt.Sprintf("server=%s lab=%s/32 devices=%t,%t,%t", g.server, g.Target, g.peers[0] != "", g.peers[1] != "", g.peers[2] != "")
	}
	if len(args) < 2 || len(args[1]) != 1 || args[1][0] < '1' || args[1][0] > '3' {
		return "error: choose device 1, 2 or 3"
	}
	i := int(args[1][0] - '1')
	if len(args) == 2 && args[0] == "revoke" {
		if g.peers[i] != "" {
			g.block()
			g.forget(i)
		}
		return "revoked"
	}
	if len(args) != 3 || args[0] != "register" || !validPeer(args[2]) || args[2] == g.server {
		return "error: expected register <device> <WireGuard public key>"
	}
	if g.owner == "" || g.owner == "-" {
		return "error: wait for a team assignment"
	}
	if g.peers[i] != "" && g.peers[i] != args[2] {
		return "error: revoke the old device first"
	}
	for j, k := range g.peers {
		if j != i && k == args[2] {
			return "error: duplicate public key"
		}
	}
	g.run("", "wg", "set", "wg0", "peer", args[2], "allowed-ips", g.Clients[i]+"/32")
	g.peers[i] = args[2]
	return fmt.Sprintf("Address = %s/32\n[Peer]\nPublicKey = %s\nAllowedIPs = %s/32", g.Clients[i], g.server, g.Target)
}
