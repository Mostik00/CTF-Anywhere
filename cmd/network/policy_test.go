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
	g := gateway{policy: policy{cfg}, server: publicKey(t), run: func(stdin, name string, args ...string) string {
		calls = append(calls, name+" "+strings.Join(args, " ")+" "+stdin)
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
	if !strings.Contains(calls[0], "active { 10.203.1.2 }") {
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
