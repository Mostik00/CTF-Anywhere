package main

import (
	"testing"
	"time"
)

func TestNetworkMode(t *testing.T) {
	a, err := openApp(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	a.labs = []string{"blue", "green"}
	a.networkEpoch = map[int]uint64{}
	a.targets = [2]string{"10.203.1.15", "10.203.2.15"}
	admin := player{t, a.handler(), nil}
	p := player{t, a.handler(), nil}
	admin.call("login", input{Code: a.key}, 200)
	admin.call("team", input{Name: "First"}, 200)
	p.call("login", input{Code: admin.view().Teams[0].Code}, 200)
	a.links[0].seen = time.Now()
	a.links[0].status.Server = "online"
	a.links[0].status.Drops.Capacity = 10
	a.links[0].status.Limits.Connections = 64
	if n := admin.view().Networks[0]; n.Drops == nil || n.Drops.Capacity != 10 || n.Limits == nil || n.Limits.Connections != 64 {
		t.Fatal("missing organizer gateway statistics")
	}
	if n := p.view().Networks[0]; n.Drops != nil || n.Limits != nil {
		t.Fatal("team received organizer statistics")
	}
	a.links[0].seen = time.Now().Add(-5 * time.Second)
	if n := admin.view().Networks[0]; n.Online || n.Drops != nil || n.Limits != nil {
		t.Fatal("offline gateway reported stale counters")
	}
	lease, _ := a.networkState(1)
	owner, open := lease.Owner, lease.Open
	if len(owner) != 64 || open || p.view().LabAddress != "" {
		t.Fatal("invalid lobby state")
	}
	if l, _ := a.networkState(2); l.Owner != "-" {
		t.Fatal("assigned unoccupied slot")
	}
	admin.call("start", input{Minutes: 5}, 200)
	if l, _ := a.networkState(1); l.Open {
		t.Fatal("lease without VM")
	}
	if v := p.view(); !v.Network || v.LabAddress != a.targets[0] || v.Workspace {
		t.Fatal("wrong team view")
	}
	for _, kind := range []string{"display", "serial", "kali"} {
		p.call("ticket", input{Name: kind}, 403)
	}
	admin.call("pause", input{}, 200)
	if l, _ := a.networkState(1); l.Epoch == 0 || l.Open {
		t.Fatal("pause failed to invalidate flows")
	}
	admin.call("rotate", input{ID: 1}, 200)
	if l, _ := a.networkState(1); l.Owner == owner {
		t.Fatal("rotation did not change owner")
	}
	admin.call("end", input{}, 200)
	if l, _ := a.networkState(1); l.Owner != "-" || l.Open {
		t.Fatal("team authorization after end")
	}
}
