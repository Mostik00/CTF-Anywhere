package main

import "testing"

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
	owner, _, open := a.networkState(1)
	if len(owner) != 64 || open != 0 || p.view().LabAddress != "" {
		t.Fatal("invalid lobby state")
	}
	if owner, _, _ := a.networkState(2); owner != "-" {
		t.Fatal("assigned unoccupied slot")
	}
	admin.call("start", input{Minutes: 5}, 200)
	if _, _, open := a.networkState(1); open != 0 {
		t.Fatal("lease without VM")
	}
	if v := p.view(); !v.Network || v.LabAddress != a.targets[0] || v.Workspace {
		t.Fatal("wrong team view")
	}
	for _, kind := range []string{"display", "serial", "kali"} {
		p.call("ticket", input{Name: kind}, 403)
	}
	admin.call("pause", input{}, 200)
	if _, epoch, open := a.networkState(1); epoch == 0 || open != 0 {
		t.Fatal("pause failed to invalidate flows")
	}
	admin.call("rotate", input{ID: 1}, 200)
	if next, _, _ := a.networkState(1); next == owner {
		t.Fatal("rotation did not change owner")
	}
	admin.call("end", input{}, 200)
	if owner, _, open := a.networkState(1); owner != "-" || open != 0 {
		t.Fatal("team authorization after end")
	}
}
