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
	add := []string{"register", "1", k}
	if !strings.HasPrefix(g.admin(add), "error:") {
		t.Fatal("device without team")
	}
	g.heartbeat("blue", "0", false, now)
	calls = nil
	for _, args := range [][]string{
		{"register", "0", k}, {"register", "4", k}, {"register", "2", g.server},
		{"register", "1", "invalid"}, {"register", "1", base64.StdEncoding.EncodeToString(make([]byte, 32))},
	} {
		if !strings.HasPrefix(g.admin(args), "error:") {
			t.Fatal("accepted malformed registration")
		}
	}
	if len(calls) != 0 {
		t.Fatalf("rejected inputs had side effects %v", calls)
	}
	if !strings.Contains(g.admin(add), "AllowedIPs = 10.203.1.15/32") || !strings.Contains(calls[0], "allowed-ips 10.203.1.2/32") {
		t.Fatal("device and service addresses must be distinct and exact")
	}
	for _, args := range [][]string{{"register", "1", publicKey(t)}, {"register", "2", k}} {
		if !strings.HasPrefix(g.admin(args), "error:") {
			t.Fatal("reused occupied slot or key")
		}
	}
	calls = nil
	g.heartbeat("blue", "0", false, now)
	if len(calls) != 0 {
		t.Fatal("opened during lobby")
	}
	g.heartbeat("blue", "0", true, now)
	if len(calls) != 1 || !strings.Contains(calls[0], "active { 10.203.1.2 }") {
		t.Fatal(calls)
	}
	for _, tc := range []struct {
		epoch string
		delta time.Duration
	}{{"0", 4 * time.Second}, {"1", 5 * time.Second}} {
		calls = nil
		g.heartbeat("blue", tc.epoch, true, now.Add(tc.delta))
		if len(calls) != 3 || !strings.HasPrefix(calls[1], "conntrack -F") {
			t.Fatal("stale flow after lease loss or reset", calls)
		}
	}
	g.heartbeat("rotated", "1", true, now.Add(6*time.Second))
	if g.peers[0] != "" || !g.last.IsZero() {
		t.Fatal("carried authorization over a code rotation")
	}
	g.admin(add)
	g.heartbeat("-", "1", false, now.Add(7*time.Second))
	if g.peers[0] != "" || !strings.HasPrefix(g.admin(add), "error:") {
		t.Fatal("registration after event end")
	}
}
