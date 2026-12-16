package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/netip"
	"os"
	"strconv"
	"time"

	"github.com/Mostik00/CTF-Anywhere/internal/labnet"
)

type linkState struct {
	clients  [3]string
	endpoint string
	seen     time.Time
	status   labnet.Status
	applied  labnet.Lease
}

func (a *app) configureLink(i int, cfg labnet.Addresses) error {
	ip, err := netip.ParseAddr(os.Getenv("CTF_NET_BIND"))
	port, e := strconv.ParseUint(os.Getenv([]string{"CTF_BLUE_PORT", "CTF_GREEN_PORT"}[i]), 10, 16)
	if err != nil || !ip.Is4() || !(ip.IsPrivate() || ip.IsLoopback()) || e != nil || port == 0 || (a.origin != "" && ip.IsLoopback()) {
		return errors.New("network practice requires a specific private LAN IPv4 address and nonzero UDP ports, or loopback for local practice")
	}
	a.links[i] = linkState{clients: cfg.Clients, endpoint: netip.AddrPortFrom(ip, uint16(port)).String()}
	return nil
}

func (a *app) blocked(slot int) (bool, bool, error) {
	var global, team bool
	err := a.db.QueryRow("SELECT EXISTS(SELECT 1 FROM network_control WHERE team=0 AND blocked=1),EXISTS(SELECT 1 FROM network_control WHERE team=? AND blocked=1)", slot).Scan(&global, &team)
	return global, team, err
}

func (a *app) networkState(slot int) (labnet.Lease, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	l := labnet.Lease{Owner: "-", Target: a.targets[slot-1], Server: a.links[slot-1].status.Server, Epoch: a.networkEpoch[slot], Sent: time.Now().UnixMilli()}
	phase, _, err := a.event()
	if err != nil {
		return l, err
	}
	if phase == "ended" {
		return l, clearNetwork(a.db, slot, a.now())
	}
	var code string
	err = a.db.QueryRow("SELECT code FROM team WHERE id=?", slot).Scan(&code)
	if errors.Is(err, sql.ErrNoRows) {
		return l, nil
	}
	if err != nil {
		return l, err
	}
	l.Owner = digest(a.key + "/network/" + code)
	all, team, err := a.blocked(slot)
	if err != nil {
		return l, err
	}
	l.Open = !all && !team && phase == "running" && a.socketExists(slot, "vm/display") && a.socketExists(slot, "vm/serial")
	rows, err := a.db.Query("SELECT slot,public FROM device WHERE team=? AND server=? AND revoked IS NULL", slot, l.Server)
	if err != nil {
		return l, err
	}
	defer rows.Close()
	for rows.Next() {
		var i int
		var k string
		if err = rows.Scan(&i, &k); err != nil {
			return l, err
		}
		l.Keys[i-1] = k
	}
	return l, rows.Err()
}

func (a *app) renew(slot int) {
	l, err := a.networkState(slot)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 750*time.Millisecond)
	defer cancel()
	c, err := dialSocket(ctx, a.socket(slot, "network/lease"))
	if err != nil {
		return
	}
	defer c.Close()
	deadline, _ := ctx.Deadline()
	c.SetDeadline(deadline)
	if json.NewEncoder(c).Encode(l) != nil {
		return
	}
	var status labnet.Status
	if json.NewDecoder(io.LimitReader(c, 1024)).Decode(&status) != nil || !labnet.ValidKey(status.Server) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	link := &a.links[slot-1]
	if status.Server != link.status.Server {
		if _, err = a.db.Exec("UPDATE device SET revoked=? WHERE team=? AND server<>? AND revoked IS NULL", a.now(), slot, status.Server); err != nil {
			return
		}
		l.Keys = [3]string{}
		l.Open = false
	}
	link.status, link.seen, link.applied = status, time.Now(), l
}

func (a *app) maintainNetworks() {
	for i := range a.labs {
		go func(slot int) {
			tick := time.NewTicker(time.Second)
			defer tick.Stop()
			for range tick.C {
				a.renew(slot)
			}
		}(i + 1)
	}
}
