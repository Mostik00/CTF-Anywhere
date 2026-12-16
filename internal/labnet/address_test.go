package labnet

import "testing"

func TestAddresses(t *testing.T) {
	for _, s := range []string{"", "10.0.0.0/16", "10.1.1.0/16", "1.2.0.0/16", "10.9.0.0/24", "fc00::/16", "10.5.0.0/16\n"} {
		if _, err := ForTeam(s, "blue"); err == nil {
			t.Errorf("unexpected pool %q", s)
		}
	}
	const pool = "172.19.0.0/16"
	if _, err := ForTeam(pool, "unknown"); err == nil {
		t.Fatal("unknown team")
	}
	seen := map[string]bool{}
	for team, want := range map[string]string{"blue": "172.19.1.15", "green": "172.19.2.15"} {
		cfg, err := ForTeam(pool, team)
		if err != nil || cfg.Target != want {
			t.Fatal(cfg, err)
		}
		for _, addr := range append(cfg.Clients[:], cfg.Target) {
			if seen[addr] {
				t.Fatal("overlapping address", addr)
			}
			seen[addr] = true
		}
	}
}
