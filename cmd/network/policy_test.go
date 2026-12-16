package main

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/Mostik00/CTF-Anywhere/internal/labnet"
)

func publicKey(t *testing.T) string {
	t.Helper()
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(key.PublicKey().Bytes())
}

func TestDevicePolicy(t *testing.T) {
	cfg, err := labnet.ForTeam("10.203.0.0/16", "blue")
	if err != nil {
		t.Fatal(err)
	}
	var calls []string
	p, err := loadPolicy(cfg, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	g := gateway{policy: p, server: publicKey(t), run: func(stdin, name string, args ...string) string {
		calls = append(calls, name+" "+strings.Join(args, " ")+" "+stdin)
		if name == "nft" && args[0] == "-j" {
			return testCounters
		}
		return ""
	}}
	now := time.Now()
	k := publicKey(t)
	l := labnet.Lease{Server: g.server, Target: cfg.Target, Owner: strings.Repeat("a", 64), Sent: now.UnixMilli(), Keys: [3]string{k}}
	for _, keys := range [][3]string{{g.server}, {k, k}, {"invalid"}, {base64.StdEncoding.EncodeToString(make([]byte, 32))}} {
		bad := l
		bad.Keys = keys
		if _, ok := g.apply(bad, now); ok {
			t.Fatal("invalid lease accepted")
		}
	}
	bad := l
	bad.Target = "10.203.2.15"
	if _, ok := g.apply(bad, now); ok {
		t.Fatal("wrong gateway")
	}
	if _, ok := g.apply(l, now.Add(2*time.Second)); ok || len(calls) > 0 {
		t.Fatal("stale lease or side effects")
	}
	if _, ok := g.apply(l, now); !ok || !g.last.IsZero() || !strings.Contains(strings.Join(calls, " "), "allowed-ips 10.203.1.2/32") {
		t.Fatal("lobby enrollment", calls)
	}
	l.Open = true
	calls = nil
	g.apply(l, now)
	if !strings.Contains(calls[len(calls)-1], "active { 10.203.1.2 }") {
		t.Fatal(calls)
	}
	for _, delta := range []time.Duration{4 * time.Second, 5 * time.Second} {
		if delta == 5*time.Second {
			l.Epoch++
		}
		calls = nil
		l.Sent = now.Add(delta).UnixMilli()
		g.apply(l, now.Add(delta))
		if !strings.HasPrefix(calls[1], "conntrack -F") {
			t.Fatal("stale flow after lease loss or reset", calls)
		}
	}
	l.Sent = now.UnixMilli()
	l.Server = publicKey(t)
	g.apply(l, now)
	if g.peers[0] != "" || !g.last.IsZero() {
		t.Fatal("restored stale registration after server change")
	}
	l.Server = g.server
	g.apply(l, now)
	l.Owner = "-"
	g.apply(l, now)
	if g.peers[0] != "" || !g.last.IsZero() {
		t.Fatal("registration after event end")
	}
}

const testCounters = `{"nftables":[{"metainfo":{}},{"counter":{"name":"web","packets":1}},{"counter":{"name":"bandwidth","packets":0}},{"counter":{"name":"starts","packets":5}},{"counter":{"name":"capacity","packets":2}},{"counter":{"name":"denied","packets":9}}]}`

func TestLimitsAndCounters(t *testing.T) {
	cfg, _ := labnet.ForTeam("10.203.0.0/16", "green")
	for key, bad := range map[string]string{"CTF_TEAM_KIB": "-1", "CTF_TEAM_RATE": "1/second", "CTF_TEAM_CONNECTIONS": "513"} {
		_, err := loadPolicy(cfg, func(k string) string {
			if k == key {
				return bad
			}
			return ""
		})
		if err == nil {
			t.Fatal("accepted invalid limit", key)
		}
	}
	p, err := loadPolicy(cfg, func(string) string { return "128" })
	if err != nil || strings.Count(p.rules(), "128 kbytes/second") != 2 || !strings.Contains(p.rules(), "ct count over 128") {
		t.Fatal("limits absent")
	}
	for _, bad := range []string{"", "{}", strings.Replace(testCounters, "denied", "other", 1), strings.Replace(testCounters, "packets", "invalid", 1)} {
		if _, ok := readCounters(bad); ok {
			t.Fatal("incomplete telemetry")
		}
	}
	if c, ok := readCounters(testCounters); !ok || c["starts"] != 5 || c["capacity"] != 2 || c["denied"] != 9 {
		t.Fatal(c)
	}
}

func TestMissingCountersBlockRenewal(t *testing.T) {
	cfg, _ := labnet.ForTeam("10.203.0.0/16", "blue")
	p, err := loadPolicy(cfg, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	key := publicKey(t)
	var flushed, renewed bool
	g := gateway{policy: p, server: publicKey(t), peers: [3]string{key}, owner: strings.Repeat("a", 64), last: now}
	g.run = func(input, name string, args ...string) string {
		if strings.Contains(input, "add element") {
			renewed = true
		}
		if name == "conntrack" {
			flushed = true
		}
		return ""
	}
	l := labnet.Lease{Server: g.server, Target: g.Target, Owner: g.owner, Sent: now.UnixMilli(), Keys: g.peers, Open: true}
	if _, ok := g.apply(l, now); ok || !flushed || renewed || !g.last.IsZero() {
		t.Fatal("missing counter must withdraw the lease")
	}
}
