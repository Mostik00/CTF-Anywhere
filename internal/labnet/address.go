// Package labnet derives the same private addresses for the portal and worker.
package labnet

import (
	"fmt"
	"net/netip"
)

type Addresses struct {
	Target  string
	Clients [3]string
}

func ForTeam(pool, team string) (Addresses, error) {
	p, err := netip.ParsePrefix(pool)
	if err != nil || !p.Addr().Is4() || !p.Addr().IsPrivate() || p.Bits() != 16 || p.Masked() != p ||
		p.Contains(netip.MustParseAddr("10.0.2.15")) || team != "blue" && team != "green" {
		return Addresses{}, fmt.Errorf("use a private IPv4 /16 disjoint from the guest and a known team")
	}
	addr := p.Addr().As4()
	addr[2] = 1
	if team == "green" {
		addr[2] = 2
	}
	addr[3] = 15
	cfg := Addresses{Target: netip.AddrFrom4(addr).String()}
	for i := range cfg.Clients {
		addr[3] = byte(i + 2)
		cfg.Clients[i] = netip.AddrFrom4(addr).String()
	}
	return cfg, nil
}
