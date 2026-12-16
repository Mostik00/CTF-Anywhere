package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/coder/websocket"
)

// Only the server selects a slot. The portal mounts each console volume read-only.
func (a *app) socket(slot int, name string) string {
	if a.consoles.root == "" || slot < 1 || slot > len(a.labs) {
		return ""
	}
	return filepath.Join(a.consoles.root, fmt.Sprint(slot), name)
}

func (a *app) socketExists(slot int, name string) bool {
	fi, err := os.Lstat(a.socket(slot, name))
	return err == nil && fi.Mode()&os.ModeSocket != 0
}

type grant struct {
	team          int
	session, kind string
	until         int64
}
type consolePool struct {
	root       string
	pending    map[string]grant
	active     map[*grant]context.CancelFunc
	handshakes int
}

func endpoint(kind string) string {
	switch kind {
	case "kali":
		return "kali/shell"
	case "serial":
		return "vm/serial"
	case "display":
		return "vm/display"
	default:
		return ""
	}
}

// The caller holds app.mu when changing grants or attaching a console.
func (p *consolePool) revoke() {
	clear(p.pending)
	for _, cancel := range p.active {
		cancel()
	}
}

func (a *app) issue(team int, session, kind string) string {
	p := &a.consoles
	if p.pending == nil {
		p.pending = make(map[string]grant)
	}
	for k, g := range p.pending {
		if g.until <= a.now() || g.session == session && g.kind == kind {
			delete(p.pending, k)
		}
	}
	key := token(32)
	p.pending[digest(key)] = grant{team, session, kind, a.now() + 15}
	return key
}

func (a *app) current(g grant) bool {
	var team int
	err := a.db.QueryRow("SELECT team FROM session WHERE hash=? AND expires>?", g.session, a.now()).Scan(&team)
	phase, _, e := a.event()
	return err == nil && e == nil && team == g.team && team > 0 && phase == "running"
}

func (a *app) redeem(key, session string, cancel context.CancelFunc) *grant {
	a.mu.Lock()
	defer a.mu.Unlock()
	p := &a.consoles
	id := digest(key)
	g, ok := p.pending[id]
	delete(p.pending, id)
	if !ok || g.until <= a.now() || g.session != session || !a.current(g) {
		return nil
	}
	count := 0
	for other := range p.active {
		if other.team == g.team && other.kind == g.kind {
			count++
		}
	}
	if endpoint(g.kind) == "" || count >= 3 || (g.kind != "kali" && count != 0) {
		return nil
	}
	if p.active == nil {
		p.active = make(map[*grant]context.CancelFunc)
	}
	p.active[&g] = cancel
	return &g
}

func (a *app) console(w http.ResponseWriter, r *http.Request) {
	name := "ctfa"
	if a.origin != "" {
		name = "__Host-ctfa"
	}
	c, err := r.Cookie(name)
	if a.networkEpoch != nil || !a.sameOrigin(r) || err != nil || a.consoles.root == "" {
		http.Error(w, "Console access denied", 403)
		return
	}
	a.mu.Lock()
	if a.consoles.handshakes >= 16 {
		a.mu.Unlock()
		http.Error(w, "Busy", 429)
		return
	}
	a.consoles.handshakes++
	a.mu.Unlock()
	defer func() { a.mu.Lock(); a.consoles.handshakes--; a.mu.Unlock() }()
	// sameOrigin above handles the configured HTTPS origin even behind a proxy.
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(8192)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	auth, stop := context.WithTimeout(ctx, 15*time.Second)
	typ, key, err := ws.Read(auth)
	stop()
	if err != nil || typ != websocket.MessageText || len(key) != 64 {
		return
	}
	g := a.redeem(string(key), digest(c.Value), cancel)
	if g == nil {
		return
	}
	defer func() { a.mu.Lock(); delete(a.consoles.active, g); a.mu.Unlock() }()
	budget := 128 << 10
	if g.kind == "display" {
		// Compressed framebuffer bursts are larger than PTY traffic.
		budget = 4 << 20
		ws.SetReadLimit(64 << 10)
	}
	dial, finish := context.WithTimeout(ctx, time.Second)
	peer, err := dialSocket(dial, a.socket(g.team, endpoint(g.kind)))
	finish()
	if err != nil {
		return
	}
	defer peer.Close()
	go func() {
		defer cancel()
		for {
			kind, b, e := ws.Read(ctx)
			if e != nil || kind != websocket.MessageBinary {
				return
			}
			if _, e = peer.Write(b); e != nil {
				return
			}
		}
	}()
	go func() {
		defer cancel()
		// Cap output, bound writes and let slow clients exert backpressure on the PTY.
		buf := make([]byte, 8192)
		var sent int
		start := time.Now()
		for {
			n, e := peer.Read(buf)
			if n > 0 {
				send, done := context.WithTimeout(ctx, 4*time.Second)
				err := ws.Write(send, websocket.MessageBinary, buf[:n])
				done()
				if err != nil {
					return
				}
				sent += n
				if sent >= budget {
					select {
					case <-time.After(time.Until(start.Add(time.Second))):
					case <-ctx.Done():
						return
					}
					sent = 0
					start = time.Now()
				}
			}
			if e != nil {
				return
			}
		}
	}()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if !a.current(*g) {
				return
			}
		}
	}
}
