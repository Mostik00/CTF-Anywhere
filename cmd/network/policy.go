package main

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Mostik00/CTF-Anywhere/internal/labnet"
)

type policy struct {
	labnet.Addresses
	labnet.Limits
}

func loadPolicy(cfg labnet.Addresses, env func(string) string) (policy, error) {
	p := policy{cfg, labnet.Limits{KiB: 1024, Rate: 24, Connections: 64}}
	for _, v := range []struct {
		name     string
		value    *int
		min, max int
	}{
		{"CTF_TEAM_KIB", &p.KiB, 64, 16384},
		{"CTF_TEAM_RATE", &p.Rate, 1, 256},
		{"CTF_TEAM_CONNECTIONS", &p.Connections, 2, 512},
	} {
		raw := env(v.name)
		if raw == "" {
			continue
		}
		n, err := strconv.Atoi(raw)
		if err != nil || n < v.min || n > v.max {
			return policy{}, fmt.Errorf("%s must be between %d and %d", v.name, v.min, v.max)
		}
		*v.value = n
	}
	return p, nil
}

// Only the exact translated destination may traverse the link. The timeout
// applies in both directions, including packets in existing connections.
func (p policy) rules() string {
	return fmt.Sprintf(`table inet ctfa {
  counter web {}
  counter bandwidth {}
  counter starts {}
  counter capacity {}
  counter denied {}
  set active {
    type ipv4_addr
    flags timeout
    timeout 3s
  }
  chain budget {
    type filter hook prerouting priority raw; policy accept;
    iifname "wg0" limit rate over %[2]d kbytes/second burst 64 kbytes counter name bandwidth drop
    iifname "lab0" limit rate over %[2]d kbytes/second burst 64 kbytes counter name bandwidth drop
    iifname "wg0" ip saddr @active ip daddr %[1]s tcp dport 80 tcp flags & (syn | ack) == syn limit rate over %[3]d/second burst %[3]d packets counter name starts drop
    iifname "wg0" ip saddr @active ip daddr %[1]s tcp dport 80 accept
    iifname "wg0" ip saddr @active ip daddr %[1]s icmp type echo-request limit rate 10/second burst 10 packets accept
    iifname "wg0" counter name denied drop
    iifname "lab0" meta nfproto ipv4 udp sport 68 udp dport 67 accept
    iifname "lab0" ip saddr 10.0.2.15 ip daddr 10.0.2.10 tcp sport 80 tcp flags & (ack | rst) != 0 accept
    iifname "lab0" ip saddr 10.0.2.15 ip daddr 10.0.2.10 icmp type echo-reply accept
    iifname "lab0" counter name denied drop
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
    ct state invalid counter name denied drop
    iifname "wg0" ct state new tcp dport 80 ct count over %[4]d counter name capacity drop
    iifname "wg0" oifname "lab0" ip saddr @active ip daddr 10.0.2.15 ct original ip daddr %[1]s ct status dnat ct direction original tcp dport 80 accept
    iifname "wg0" oifname "lab0" ip saddr @active ip daddr 10.0.2.15 ct original ip daddr %[1]s ct status dnat ct direction original icmp type echo-request accept
    iifname "lab0" oifname "wg0" ip saddr 10.0.2.15 ip daddr @active ct direction reply ct status dnat ct state established tcp sport 80 tcp flags & (syn | ack) == (syn | ack) counter name web
    iifname "lab0" oifname "wg0" ip saddr 10.0.2.15 ip daddr @active ct direction reply ct status dnat ct state established accept
    counter name denied
  }
  chain post {
    type nat hook postrouting priority srcnat; policy accept;
    oifname "lab0" ip daddr 10.0.2.15 ct status dnat snat ip to 10.0.2.10
  }
}
`, p.Target, p.KiB, p.Rate, p.Connections)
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
	status := labnet.Status{Server: g.server, Limits: g.Limits}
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
	counts, ok := readCounters(g.run("", "nft", "-j", "list", "counters", "table", "inet", "ctfa"))
	if !ok {
		g.block()
		return labnet.Status{}, false
	}
	status.Drops = labnet.Drops{Bandwidth: counts["bandwidth"], Starts: counts["starts"], Capacity: counts["capacity"], Denied: counts["denied"]}
	if counts["web"] > g.packets && l.Open {
		g.lastWeb = now
	}
	g.packets = counts["web"]
	status.WebReply = l.Open && now.Sub(g.lastWeb) < 30*time.Second
	if l.Open {
		g.heartbeat(now)
	}
	return status, true
}

func readCounters(raw string) (map[string]uint64, bool) {
	var out struct {
		Nftables []struct {
			Counter *struct {
				Name    string
				Packets *uint64
			}
		}
	}
	if json.Unmarshal([]byte(raw), &out) != nil {
		return nil, false
	}
	m := map[string]uint64{}
	for _, obj := range out.Nftables {
		if c := obj.Counter; c != nil && c.Packets != nil {
			m[c.Name] = *c.Packets
		}
	}
	for _, key := range []string{"web", "bandwidth", "starts", "capacity", "denied"} {
		if _, ok := m[key]; !ok {
			return nil, false
		}
	}
	return m, true
}
