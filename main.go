package main

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log"
	_ "modernc.org/sqlite"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Mostik00/CTF-Anywhere/internal/labnet"
)

//go:embed web/*
var assets embed.FS

type app struct {
	db           *sql.DB
	key, origin  string
	labs         []string
	now          func() int64
	mu           sync.Mutex
	limits       map[string]bucket
	consoles     consolePool
	mediaDir     string
	uploading    bool
	networkEpoch map[int]uint64 // non-nil only in the network prototype
	targets      [2]string
	links        [2]linkState
}

func token(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func digest(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

func openApp(dir string) (*app, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "organizer.key")
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		b = []byte(token(24))
		if err = os.WriteFile(path, b, 0600); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	key := strings.TrimSpace(string(b))
	if len(key) < 32 {
		return nil, errors.New("invalid organizer.key")
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "event.db"))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	return &app{db: db, key: key, limits: map[string]bucket{}, now: func() int64 { return time.Now().Unix() }}, nil
}

const schema = `PRAGMA journal_mode=WAL;
PRAGMA foreign_keys=ON;
CREATE TABLE IF NOT EXISTS event(id INTEGER PRIMARY KEY, phase TEXT, clock INTEGER);
INSERT OR IGNORE INTO event VALUES(1,'lobby',0);
CREATE TABLE IF NOT EXISTS deployment(id INTEGER PRIMARY KEY CHECK(id=1),mode TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS team(id INTEGER PRIMARY KEY, name TEXT UNIQUE COLLATE NOCASE, code TEXT UNIQUE, flag TEXT);
CREATE TABLE IF NOT EXISTS session(hash TEXT PRIMARY KEY, team INTEGER, expires INTEGER);
CREATE TABLE IF NOT EXISTS challenge(id INTEGER PRIMARY KEY,title TEXT UNIQUE COLLATE NOCASE,category TEXT,body TEXT,points INTEGER,answer TEXT);
CREATE TABLE IF NOT EXISTS solve(team INTEGER REFERENCES team(id),challenge INTEGER REFERENCES challenge(id),solved INTEGER, PRIMARY KEY(team,challenge));
CREATE TABLE IF NOT EXISTS media(id INTEGER PRIMARY KEY CHECK(id=1),kind TEXT,sha TEXT,bytes INTEGER);
CREATE TABLE IF NOT EXISTS media_source(id INTEGER PRIMARY KEY CHECK(id=1),kind TEXT,sha TEXT,cpu INTEGER,ram INTEGER);
CREATE TABLE IF NOT EXISTS vm_resources(id INTEGER PRIMARY KEY CHECK(id=1),cpu INTEGER NOT NULL,ram INTEGER NOT NULL);
INSERT OR IGNORE INTO vm_resources VALUES(1,1,384);
CREATE TABLE IF NOT EXISTS network_control(team INTEGER PRIMARY KEY,blocked INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS enrollment(hash TEXT PRIMARY KEY,team INTEGER REFERENCES team(id),expires INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS device(id INTEGER PRIMARY KEY,team INTEGER REFERENCES team(id),slot INTEGER NOT NULL CHECK(slot BETWEEN 1 AND 3),
 name TEXT NOT NULL,public TEXT NOT NULL,server TEXT NOT NULL,session TEXT NOT NULL,created INTEGER NOT NULL, revoked INTEGER);
CREATE UNIQUE INDEX IF NOT EXISTS active_slot ON device(team,slot) WHERE revoked IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS active_key ON device(public) WHERE revoked IS NULL;
`

func (a *app) seed() error {
	for _, c := range []struct {
		title, kind, body, answer string
		points                    int
	}{
		{"Backwards compatible", "Warm-up", "A message arrived backwards. Read it from right to left, including the braces.\n\n}tfel_nrut{FTC", "CTF{turn_left}", 50},
		{"Night shift", "Codes", "Each letter inside the braces has moved three places forward in the alphabet. Undo that shift.\n\nCTF{prrqolw}", "CTF{moonlit}", 100},
		{"Short wave", "Logic", "Read the eight-bit groups as decimal numbers, then as ASCII letters. Wrap the word in CTF{...}.\n\n01110111 01100001 01110110 01100101", "CTF{wave}", 150},
	} {
		if _, err := a.db.Exec("INSERT OR IGNORE INTO challenge(title,category,body,points,answer) VALUES(?,?,?,?,?)", c.title, c.kind, c.body, c.points, digest(c.answer)); err != nil {
			return err
		}
	}
	if len(a.labs) > 0 {
		_, err := a.db.Exec("INSERT OR IGNORE INTO challenge(id,title,category,body,points,answer) VALUES(-1,?,?,?,?,?)", "Lights out", "Team lab", "Turn off all nine lights. A tap flips one light and its horizontal and vertical neighbors. Your team shares this board.", 200, "")
		return err
	}
	return nil
}

func (a *app) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if a.db.Ping() != nil {
			http.Error(w, "Storage unavailable", 503)
			return
		}
		fmt.Fprintln(w, "ok")
	})
	mux.HandleFunc("POST /api/{action}", a.api)
	mux.HandleFunc("GET /console", a.console)
	mux.HandleFunc("POST /media", a.upload)
	files, _ := fs.Sub(assets, "web")
	mux.Handle("GET /", http.FileServer(http.FS(files)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; object-src 'none'; form-action 'self'")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})
}

func (a *app) allowed(r *http.Request) bool {
	if r.Header.Get("Content-Type") != "application/json" {
		return false
	}
	return a.sameOrigin(r)
}

func (a *app) sameOrigin(r *http.Request) bool {
	if len(r.Header.Values("Origin")) != 1 {
		return false
	}
	origin := r.Header.Get("Origin")
	if a.origin != "" {
		return origin == a.origin
	}
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return (host == "localhost" || host == "127.0.0.1" || host == "::1") && origin == "http://"+r.Host
}

func main() {
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	addr := os.Getenv("CTF_LISTEN")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	dir := os.Getenv("CTF_DATA")
	if dir == "" {
		dir = "data"
	}
	var h http.Handler
	switch cmd {
	case "lab":
		h = newBoard()
		if socket := os.Getenv("CTF_BOARD_SOCKET"); socket != "" {
			_ = os.Remove(socket)
			listener, err := net.Listen("unix", socket)
			if err != nil {
				log.Fatal(err)
			}
			go func() {
				log.Fatal((&http.Server{Handler: h, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second}).Serve(listener))
			}()
		}
	case "health":
		resp, err := (&http.Client{Timeout: 2 * time.Second}).Get("http://127.0.0.1:8080/healthz")
		if err != nil || resp.StatusCode != 200 {
			os.Exit(1)
		}
		resp.Body.Close()
		return
	case "key":
		b, err := os.ReadFile(filepath.Join(dir, "organizer.key"))
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(strings.TrimSpace(string(b)))
		return
	case "serve":
		a, err := openApp(dir)
		if err != nil {
			log.Fatal(err)
		}
		defer a.db.Close()
		a.origin = os.Getenv("CTF_ORIGIN")
		if a.origin != "" {
			u, err := url.Parse(a.origin)
			if err != nil || u.Host == "" || a.origin != "https://"+u.Host {
				log.Fatal("CTF_ORIGIN must be https://hostname with no trailing slash")
			}
		}
		if labs := os.Getenv("CTF_LABS"); labs != "" {
			a.labs = strings.Split(labs, ",")
		}
		workers := os.Getenv("CTF_WORKERS") == "1"
		if os.Getenv("CTF_NETWORK") == "1" && !workers {
			log.Fatal("network practice requires VM workers")
		}
		if workers {
			a.consoles.root = "/slots"
			a.mediaDir = "/media"
			if os.Getenv("CTF_NETWORK") == "1" {
				if len(a.labs) != len(a.targets) {
					log.Fatal("network mode requires two lab slots")
				}
				for i, team := range []string{"blue", "green"} {
					cfg, e := labnet.ForTeam(os.Getenv("CTF_NET_POOL"), team)
					if e != nil {
						log.Fatal(e)
					}
					a.targets[i] = cfg.Target
					if err := a.configureLink(i, cfg); err != nil {
						log.Fatal(err)
					}
				}
				a.networkEpoch = make(map[int]uint64)
			}
		}
		if err = a.bindDeployment(); err != nil {
			log.Fatal(err)
		}
		if err = a.seed(); err != nil {
			log.Fatal(err)
		}
		if a.networkEpoch != nil {
			go a.maintainNetworks()
		}
		if workers {
			go a.maintainVMs()
		}
		h = a.handler()
		log.Printf("CTF Anywhere on %s. Run the key command for organizer access.", addr)
	default:
		log.Fatal("usage: ctfanywhere [serve|key|lab|health]")
	}
	s := &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 45 * time.Second}
	log.Fatal(s.ListenAndServe())
}
