package main

import (
	"net/http/httptest"
	"testing"
)

func TestDeploymentBinding(t *testing.T) {
	for _, mode := range []string{"static", "puzzles", "interactive", "practice"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			open := func(mode string) *app {
				a, err := openApp(dir)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { a.db.Close() })
				if mode != "static" {
					a.labs = []string{"blue", "green"}
				}
				if mode == "practice" || mode == "interactive" {
					a.mediaDir = dir
				}
				if mode == "practice" {
					a.networkEpoch = map[int]uint64{}
				}
				return a
			}
			a := open(mode)
			if err := a.bindDeployment(); err != nil {
				t.Fatal(err)
			}
			if err := a.seed(); err != nil {
				t.Fatal(err)
			}
			admin := player{t, a.handler(), nil}
			admin.call("login", input{Code: a.key}, 200)
			admin.call("team", input{Name: "Blue"}, 200)
			admin.call("start", input{Minutes: 10}, 200)
			admin.call("pause", input{}, 200)
			before := admin.view()
			if before.Mode != mode {
				t.Fatal("wrong dashboard mode")
			}
			a.db.Close()
			for _, other := range []string{"static", "puzzles", "interactive", "practice"} {
				b := open(other)
				err := b.bindDeployment()
				if (err == nil) != (mode == other) {
					t.Fatalf("opening %s as %s returned %v", mode, other, err)
				}
				b.db.Close()
			}
			b := open(mode)
			admin.h = b.handler()
			if after := admin.view(); after.Phase != "paused" || after.Teams[0] != before.Teams[0] || b.key != a.key {
				t.Fatal("deployment check changed the event")
			}
		})
	}
}

func TestUpgradePractice(t *testing.T) {
	a, err := openApp(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	a.labs = []string{"blue", "green"}
	a.mediaDir = t.TempDir()
	a.consoles.root = t.TempDir()
	// An unmarked event from a previous release with imported media,
	// a solve, custom resources and a suspended network.
	if _, err := a.db.Exec(`INSERT INTO team VALUES(1,'Blue','code','flag');
		INSERT INTO challenge VALUES(-2,'Demo','VM lab','Task',75,'answer');
		INSERT INTO solve VALUES(1,-2,123);
		INSERT INTO media VALUES(1,'iso','test',512);
		UPDATE vm_resources SET cpu=2,ram=512;
		INSERT INTO network_control VALUES(1,1);`); err != nil {
		t.Fatal(err)
	}
	if err := a.bindDeployment(); err == nil {
		t.Fatal("accepted a previous practice event in interactive mode")
	}
	a.networkEpoch = map[int]uint64{}
	if err := a.bindDeployment(); err != nil {
		t.Fatal(err)
	}
	v, err := a.snapshot(0, "paused", 100, "")
	if err != nil {
		t.Fatal(err)
	}
	if !v.Network || v.Workspace || !v.Networks[0].Isolated || v.Teams[0].Score != 75 ||
		v.Media.SHA != "test" || v.Media.Resources.RAM != 512 || v.Media.Resources.CPU != 2 || v.Media.FixedRAM != 2560 {
		t.Fatal("practice upgrade lost event settings")
	}
	p := player{t, a.handler(), nil}
	p.call("login", input{Code: "code"}, 200)
	r := httptest.NewRequest("GET", "http://localhost/console", nil)
	r.AddCookie(p.cookie)
	r.Header.Set("Origin", "http://localhost")
	w := httptest.NewRecorder()
	p.h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("practice WebSocket returned %d", w.Code)
	}
}
