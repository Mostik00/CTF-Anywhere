package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type player struct {
	t      *testing.T
	h      http.Handler
	cookie *http.Cookie
}

func (p *player) call(action string, in input, status int) string {
	p.t.Helper()
	body, _ := json.Marshal(in)
	r := httptest.NewRequest("POST", "http://localhost/api/"+action, strings.NewReader(string(body)))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", "http://localhost")
	if p.cookie != nil {
		r.AddCookie(p.cookie)
	}
	w := httptest.NewRecorder()
	p.h.ServeHTTP(w, r)
	if w.Code != status {
		p.t.Fatalf("%s: got %d, want %d: %s", action, w.Code, status, w.Body.String())
	}
	if cookies := w.Result().Cookies(); len(cookies) > 0 {
		p.cookie = cookies[0]
	}
	return w.Body.String()
}

func (p *player) view() view {
	p.t.Helper()
	var s view
	if err := json.Unmarshal([]byte(p.call("state", input{}, 200)), &s); err != nil {
		p.t.Fatal(err)
	}
	return s
}

func (p *player) board(cell int) boardState {
	p.t.Helper()
	var b boardState
	if err := json.Unmarshal([]byte(p.call("lab", input{Cell: cell}, 200)), &b); err != nil {
		p.t.Fatal(err)
	}
	return b
}

func TestTournament(t *testing.T) {
	dir := t.TempDir()
	a, err := openApp(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	now := int64(1000)
	a.now = func() int64 { return now }
	one, two := httptest.NewServer(newBoard()), httptest.NewServer(newBoard())
	defer one.Close()
	defer two.Close()
	a.labs = []string{one.URL, two.URL}
	if err = a.seed(); err != nil {
		t.Fatal(err)
	}
	h := a.handler()
	admin, blue, green := player{t, h, nil}, player{t, h, nil}, player{t, h, nil}
	admin.call("state", input{}, 401)
	admin.call("login", input{Code: a.key}, 200)
	admin.call("start", input{Minutes: 30}, 400)
	admin.call("team", input{Name: "Blue"}, 200)
	admin.call("team", input{Name: "Green"}, 200)
	admin.call("team", input{Name: "Extra"}, 409)
	admin.call("challenge", input{Title: "Secret", Body: "Only when active", Flag: "CTF{yes}", Points: 40}, 200)
	teams := admin.view().Teams
	blue.call("login", input{Code: teams[0].Code}, 200)
	green.call("login", input{Code: teams[1].Code}, 200)
	lobby := blue.call("state", input{}, 200)
	for _, secret := range []string{teams[1].Code, a.key, "Only when active", "CTF{yes}"} {
		if strings.Contains(lobby, secret) {
			t.Fatal("sensitive state leaked")
		}
	}
	blue.call("start", input{Minutes: 1}, 403)
	blue.call("lab", input{Cell: 0}, 403)
	admin.call("start", input{Minutes: 1}, 200)
	challengeID := blue.view().Challenges[0].ID
	blue.call("submit", input{ID: challengeID, Flag: "no"}, 400)
	blue.call("submit", input{ID: challengeID, Flag: "CTF{yes}"}, 200)
	blue.call("submit", input{ID: challengeID, Flag: "CTF{yes}"}, 409)
	if admin.view().Teams[0].Score != 40 {
		t.Fatal("incorrect score")
	}
	before := green.board(-1)
	b := blue.board(-1)
	moves := solution(b.Lights)
	if moves <= 0 {
		t.Fatal("unsolvable or empty board")
	}
	for i := 0; i < 9; i++ {
		if moves&(1<<i) != 0 {
			b = blue.board(i)
		}
	}
	if b.Lights != 0 || b.Flag == "" {
		t.Fatal("missing lab flag")
	}
	if green.board(-1) != before {
		t.Fatal("team state leaked")
	}
	green.call("submit", input{ID: -1, Flag: b.Flag}, 400)
	blue.call("submit", input{ID: -1, Flag: b.Flag}, 200)
	now += 15
	admin.call("pause", input{}, 200)
	now += 180
	if s := blue.view(); s.Phase != "paused" || s.Left != 45 {
		t.Fatal(s)
	}
	green.call("submit", input{ID: challengeID, Flag: "CTF{yes}"}, 403)
	admin.call("resume", input{}, 200)
	now += 45
	if blue.view().Phase != "ended" {
		t.Fatal("timer did not expire")
	}
	green.call("submit", input{ID: challengeID, Flag: "CTF{yes}"}, 403)
	green.call("logout", input{}, 200)
	green.call("state", input{}, 401)
	if err = a.db.Close(); err != nil {
		t.Fatal(err)
	}
	restored, err := openApp(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.db.Close()
	restored.now = a.now
	restored.labs = a.labs
	if err = restored.seed(); err != nil {
		t.Fatal(err)
	}
	admin.h = restored.handler()
	if restored.key != a.key || admin.view().Teams[0].Score != 240 {
		t.Fatal("event did not persist")
	}
}

func solution(start int) int {
	for moves := 0; moves < 512; moves++ {
		b := start
		for i := 0; i < 9; i++ {
			if moves&(1<<i) != 0 {
				b = flip(b, i)
			}
		}
		if b == 0 {
			return moves
		}
	}
	return -1
}

func TestOrigins(t *testing.T) {
	a := &app{}
	r := httptest.NewRequest("POST", "http://localhost/api/login", nil)
	r.Header.Set("Content-Type", "application/json")
	for _, origin := range []string{"", "null", "https://lab.example", "http://localhost:9000"} {
		r.Header.Set("Origin", origin)
		if a.allowed(r) {
			t.Fatalf("allowed %q", origin)
		}
	}
	a.origin = "https://play.example"
	r.Header.Set("Origin", "https://play.example")
	if !a.allowed(r) {
		t.Fatal("configured HTTPS origin denied")
	}
}

func TestStaticOnly(t *testing.T) {
	a, err := openApp(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	if err = a.seed(); err != nil {
		t.Fatal(err)
	}
	p := player{t, a.handler(), nil}
	p.call("login", input{Code: a.key}, 200)
	if len(p.view().Challenges) != 3 {
		t.Fatal("expected three static puzzles")
	}
	for i := 0; i < 39; i++ {
		p.call("login", input{Code: "invalid"}, 401)
	}
	p.call("login", input{Code: "invalid"}, 429)
}
