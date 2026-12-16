package main

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"github.com/Mostik00/CTF-Anywhere/internal/labnet"
	"strings"
	"testing"
	"time"
)

func TestEnrollment(t *testing.T) {
	a, err := openApp(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	now := int64(1000)
	a.now = func() int64 { return now }
	a.labs = []string{"blue", "green"}
	admin := player{t, a.handler(), nil}
	first, second, other := player{t, a.handler(), nil}, player{t, a.handler(), nil}, player{t, a.handler(), nil}
	admin.call("login", input{Code: a.key}, 200)
	admin.call("team", input{Name: "Blue"}, 200)
	admin.call("team", input{Name: "Green"}, 200)
	teams := admin.view().Teams
	first.call("login", input{Code: teams[0].Code}, 200)
	second.call("login", input{Code: teams[0].Code}, 200)
	other.call("login", input{Code: teams[1].Code}, 200)
	admin.call("invite", input{ID: 1}, 409)
	a.networkEpoch = map[int]uint64{}
	admin.call("invite", input{ID: 1}, 503)
	key := func() string {
		k, e := ecdh.X25519().GenerateKey(rand.Reader)
		if e != nil {
			t.Fatal(e)
		}
		return base64.StdEncoding.EncodeToString(k.PublicKey().Bytes())
	}
	for i, name := range []string{"blue", "green"} {
		cfg, _ := labnet.ForTeam("10.203.0.0/16", name)
		a.targets[i] = cfg.Target
		a.links[i] = linkState{clients: cfg.Clients, seen: time.Now(), status: labnet.Status{Server: key()}}
	}
	first.call("invite", input{ID: 1}, 403)
	first.call("isolate", input{ID: 2}, 403)
	invite := func() string {
		var code string
		if e := json.Unmarshal([]byte(admin.call("invite", input{ID: 1}, 200)), &code); e != nil {
			t.Fatal(e)
		}
		return code
	}
	d := input{Name: "laptop", PublicKey: key(), Code: teams[0].Code}
	first.call("enroll", d, 403)
	d.Code = invite()
	first.call("cancelInvites", input{ID: 1}, 403)
	if admin.view().Networks[0].Pending != 1 {
		t.Fatal("invitation not reserved")
	}
	admin.call("cancelInvites", input{ID: 1}, 200)
	first.call("enroll", d, 403)
	d.Code = invite()
	now += 600
	first.call("enroll", d, 403)
	d.Code = invite()
	other.call("enroll", d, 403)
	d.ID = 2
	first.call("enroll", d, 400)
	d.ID = 0
	var cfg profile
	if e := json.Unmarshal([]byte(first.call("enroll", d, 200)), &cfg); e != nil || cfg.Target != "10.203.1.15" || cfg.Address != "10.203.1.2" {
		t.Fatal("profile")
	}
	first.call("enroll", d, 403)
	if strings.Contains(first.call("state", input{}, 200), d.PublicKey) || len(other.view().Networks) != 1 || len(other.view().Networks[0].Devices) > 0 {
		t.Fatal("device information leaked")
	}
	device := first.view().Networks[0].Devices[0]
	if !device.Mine || second.view().Networks[0].Devices[0].Mine {
		t.Fatal("device ownership")
	}
	second.call("revoke", input{ID: device.ID}, 404)
	other.call("revoke", input{ID: device.ID}, 404)
	d.Code = invite()
	first.call("enroll", d, 409)
	d.PublicKey = key()
	first.call("enroll", d, 200)
	last := invite()
	admin.call("invite", input{ID: 1}, 409)
	first.call("revoke", input{ID: device.ID}, 200)
	l, e := a.networkState(1)
	if e != nil || l.Keys[0] != "" || l.Keys[1] != d.PublicKey {
		t.Fatal("revocation or retry")
	}
	admin.call("isolate", input{}, 200)
	admin.call("isolate", input{ID: 1}, 200)
	admin.call("restore", input{}, 200)
	admin.call("invite", input{ID: 1}, 409)
	admin.call("restore", input{ID: 1}, 200)
	admin.call("rotate", input{ID: 1}, 200)
	if len(admin.view().Networks[0].Devices) != 0 {
		t.Fatal("registration after rotation")
	}
	first.call("login", input{Code: admin.view().Teams[0].Code}, 200)
	first.call("enroll", input{Name: "laptop", PublicKey: key(), Code: last}, 403)
}
