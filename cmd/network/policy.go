package main

import (
	"encoding/hex"
	"fmt"
	"github.com/Mostik00/CTF-Anywhere/internal/labnet"
	"strconv"
	"strings"
	"time"
)

type policy struct{ labnet.Addresses }

// Only the exact translated destination may traverse the link. The timeout
// applies in both directions, including packets in existing connections.
func (p policy) rules() string {
	return fmt.Sprintf(`table inet ctfa {
  counter web {}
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
    iifname "lab0" oifname "wg0" ip saddr 10.0.2.15 ip daddr @active ct direction reply ct status dnat ct state established tcp sport 80 tcp flags & (syn | ack) == (syn | ack) counter name web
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
	server  string
	peers   [3]string
	owner   string
	epoch   uint64
	last    time.Time
	lastWeb time.Time
	packets uint64
	run     func(string, string, ...string) string
}

func (g *gateway) block() {
	g.run("flush set inet ctfa active\n", "nft", "-f", "-")
	// Only this team's network namespace is visible here.
	g.run("", "conntrack", "-F")
	g.last = time.Time{}
	g.lastWeb = time.Time{}
}

func (g *gateway) forget(i int) {
	if g.peers[i] != "" {
		g.run("", "wg", "set", "wg0", "peer", g.peers[i], "remove")
		g.peers[i] = ""
	}
}

func (g *gateway) heartbeat(now time.Time) {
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

func (g *gateway) summary() string {
	return fmt.Sprintf("server=%s lab=%s/32 devices=%t,%t,%t", g.server, g.Target, g.peers[0] != "", g.peers[1] != "", g.peers[2] != "")
}

// Verify the entire desired set before changing any peer. A new server
// identity requires fresh enrollment, even with the same event database.
func (g *gateway) apply(l labnet.Lease, now time.Time) (labnet.Status, bool) {
	owner, err := hex.DecodeString(l.Owner)
	age := now.Sub(time.UnixMilli(l.Sent))
	if l.Target != g.Target || age < 0 || age > time.Second || l.Owner != "-" && (err != nil || len(owner) != 32) {
		return labnet.Status{}, false
	}
	if l.Server != g.server || l.Owner == "-" {
		l.Keys = [3]string{}
		l.Open = false
	}
	if g.peers != l.Keys {
		seen := map[string]bool{g.server: true}
		for _, key := range l.Keys {
			if key == "" {
				continue
			}
			if seen[key] || !labnet.ValidKey(key) {
				return labnet.Status{}, false
			}
			seen[key] = true
		}
	}
	// Never reuse a flow after a reset, missed lease or membership change.
	if l.Owner != g.owner || l.Keys != g.peers || l.Epoch != g.epoch ||
		!g.last.IsZero() && (!l.Open || now.Sub(g.last) >= 3*time.Second) {
		g.block()
		g.owner, g.epoch = l.Owner, l.Epoch
	}
	if l.Keys != g.peers {
		for i := range g.peers {
			if g.peers[i] != l.Keys[i] {
				g.forget(i)
			}
		}
		for i, key := range l.Keys {
			if key != "" && key != g.peers[i] {
				g.run("", "wg", "set", "wg0", "peer", key, "allowed-ips", g.Clients[i]+"/32")
				g.peers[i] = key
			}
		}
	}
	if l.Open {
		g.heartbeat(now)
	}
	status := labnet.Status{Server: g.server}
	if g.peers != [3]string{} {
		for _, line := range strings.Split(g.run("", "wg", "show", "wg0", "latest-handshakes"), "\n") {
			fields := strings.Fields(line)
			if len(fields) != 2 {
				continue
			}
			for i, key := range g.peers {
				if key == fields[0] {
					status.Handshakes[i], _ = strconv.ParseInt(fields[1], 10, 64)
				}
			}
		}
	}
	// Observe only the counter of permitted TCP handshake responses. No
	// active checks from the gateway and no guest content enters the portal.
	fields := strings.Fields(g.run("", "nft", "list", "counter", "inet", "ctfa", "web"))
	for i, field := range fields {
		if field == "packets" && i+1 < len(fields) {
			n, err := strconv.ParseUint(fields[i+1], 10, 64)
			if err == nil && n > g.packets && l.Open {
				g.lastWeb = now
			}
			g.packets = n
		}
	}
	status.WebReply = l.Open && now.Sub(g.lastWeb) < 30*time.Second
	return status, true
}
