package main

import (
	"bytes"
	"encoding/binary"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestTickets(t *testing.T) {
	a, e := openApp(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer a.db.Close()
	now := int64(50)
	a.now = func() int64 { return now }
	a.labs = []string{"test"}
	a.consoles.root = t.TempDir()
	admin := player{t, a.handler(), nil}
	p := player{t, a.handler(), nil}
	admin.call("login", input{Code: a.key}, 200)
	admin.call("team", input{Name: "First"}, 200)
	p.call("login", input{Code: admin.view().Teams[0].Code}, 200)
	p.call("ticket", input{Name: "kali"}, 403)
	admin.call("start", input{Minutes: 5}, 200)
	admin.call("resources", input{CPU: 1, RAM: 384}, 409)
	admin.call("ticket", input{Name: "kali"}, 403)
	admin.call("ticket", input{Name: "display"}, 403)
	p.call("ticket", input{Name: "display"}, 503)
	p.call("ticket", input{Name: "vm/display"}, 400)
	p.call("resources", input{CPU: 1, RAM: 384}, 403)
	p.call("ticket", input{Name: "kali"}, 503)
	for _, origin := range []string{"", "null", "https://lab.example", "http://localhost:9000"} {
		r := httptest.NewRequest("GET", "http://localhost/console", nil)
		r.AddCookie(p.cookie)
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		p.h.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatal("allowed untrusted WebSocket origin", origin)
		}
	}
	session := digest(p.cookie.Value)
	issue := func() string { return a.issue(1, session, "kali") }
	nop := func() {}
	if a.redeem(issue(), "other", nop) != nil {
		t.Fatal("wrong session")
	}
	expired := issue()
	now += 15
	if a.redeem(expired, session, nop) != nil {
		t.Fatal("expired ticket")
	}
	key := issue()
	revoked := false
	displayRevoked := false
	displayKey := a.issue(1, session, "display")
	d := a.redeem(displayKey, session, func() { displayRevoked = true })
	if d == nil || endpoint(d.kind) != "vm/display" || a.redeem(displayKey, session, nop) != nil {
		t.Fatal("invalid display grant")
	}
	if a.redeem(a.issue(1, session, "display"), session, nop) != nil {
		t.Fatal("allowed multiple display viewers")
	}
	g := a.redeem(key, session, func() { revoked = true })
	if g == nil || g.team != 1 || a.redeem(key, session, nop) != nil {
		t.Fatal("ticket redemption")
	}
	for i := 0; i < 2; i++ {
		if a.redeem(issue(), session, nop) == nil {
			t.Fatal("missing slot")
		}
	}
	if a.redeem(issue(), session, nop) != nil {
		t.Fatal("too many shells")
	}
	admin.call("pause", input{}, 200)
	if !revoked || !displayRevoked || a.current(*g) {
		t.Fatal("pause did not revoke")
	}
	admin.call("resume", input{}, 200)
	p.call("logout", input{}, 200)
	if a.current(*g) {
		t.Fatal("logout did not revoke")
	}
}

func TestMediaImport(t *testing.T) {
	a, e := openApp(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer a.db.Close()
	a.mediaDir = t.TempDir()
	a.labs = []string{"test"}
	admin := player{t, a.handler(), nil}
	p := player{t, a.handler(), nil}
	admin.call("login", input{Code: a.key}, 200)
	admin.call("team", input{Name: "First"}, 200)
	p.call("login", input{Code: admin.view().Teams[0].Code}, 200)
	image := make([]byte, 512)
	upload := func(who *player, origin string, code int) {
		t.Helper()
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		form.WriteField("challenge", `{"Title":"VM","Body":"Type a letter","Flag":"OK","Points":75}`)
		part, _ := form.CreateFormFile("image", "../../disk.img")
		part.Write(image)
		form.Close()
		r := httptest.NewRequest("POST", "http://localhost/media", &body)
		r.AddCookie(who.cookie)
		r.Header.Set("Content-Type", form.FormDataContentType())
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		who.h.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("upload got %d: %s", w.Code, w.Body.String())
		}
	}
	const origin = "http://localhost"
	upload(&p, origin, 403)
	upload(&admin, "https://lab.example", 403)
	upload(&admin, origin, 400)
	image[510] = 85
	image[511] = 170
	upload(&admin, origin, 200)
	m := admin.view().Media
	if m == nil || m.Resources.CPU != 1 || m.Resources.RAM != 384 {
		t.Fatal("unexpected VM defaults")
	}
	admin.call("resources", input{CPU: 3, RAM: 512}, 400)
	admin.call("resources", input{CPU: 1, RAM: 513}, 400)
	admin.call("resources", input{CPU: 1, RAM: 384}, 409)
	if admin.view().Media.Resources != m.Resources {
		t.Fatal("failed request changed settings")
	}
	if m == nil || m.Kind != "raw" || m.SHA != digest(string(image)) || p.view().Media != nil {
		t.Fatal("unexpected media")
	}
	if _, e = os.Stat(filepath.Join(a.mediaDir, m.SHA)); e != nil {
		t.Fatal(e)
	}
	admin.call("start", input{Minutes: 2}, 503)
	if _, e = a.db.Exec("UPDATE event SET phase='running',clock=?", a.now()+60); e != nil {
		t.Fatal(e)
	}
	upload(&admin, origin, 409)
	p.call("submit", input{ID: -2, Flag: "OK"}, 200)
	if p.view().Teams[0].Score != 75 {
		t.Fatal("VM score missing")
	}
}

func TestRotateAndTies(t *testing.T) {
	a, err := openApp(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	host := player{t, a.handler(), nil}
	one := player{t, a.handler(), nil}
	two := player{t, a.handler(), nil}
	host.call("login", input{Code: a.key}, 200)
	host.call("team", input{Name: "Blue"}, 200)
	host.call("team", input{Name: "Green"}, 200)
	teams := host.view().Teams
	if teams[0].Rank != 1 || teams[1].Rank != 1 {
		t.Fatal("ties should share first place")
	}
	one.call("login", input{Code: teams[0].Code}, 200)
	two.call("login", input{Code: teams[1].Code}, 200)
	two.call("rotate", input{ID: 1}, 403)
	host.call("rotate", input{ID: 1}, 200)
	one.call("state", input{}, 401)
	one.call("login", input{Code: teams[0].Code}, 401)
	one.call("login", input{Code: host.view().Teams[0].Code}, 200)
	if two.view().Me != 2 {
		t.Fatal("unrelated session revoked")
	}
}

func TestImageHeaders(t *testing.T) {
	b := make([]byte, 65536)
	copy(b[32769:], "CD001")
	if format("lab.iso", b, 65536) != "iso" || format("lab.img", b, 65536) != "" {
		t.Fatal("ISO detection")
	}
	copy(b, "QFI\xfb")
	binary.BigEndian.PutUint32(b[4:], 3)
	binary.BigEndian.PutUint64(b[24:], 1024)
	if format("lab.qcow2", b, 65536) != "qcow2" {
		t.Fatal("QCOW2 detection")
	}
	for _, offset := range []int{8, 16, 32, 72} {
		b[offset] = 1
		if format("lab.qcow2", b, 65536) != "" {
			t.Fatal("unsafe QCOW2 header")
		}
		b[offset] = 0
	}
}
