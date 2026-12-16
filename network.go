package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// The portal can signal ownership changes and power state. Only the local
// gateway administrator can supply device keys. No routes cross the socket.
func (a *app) networkState(slot int) (owner string, epoch uint64, open int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	epoch = a.networkEpoch[slot]
	phase, _, err := a.event()
	if err != nil {
		return "", epoch, 0
	}
	if phase == "ended" {
		return "-", epoch, 0
	}
	var code string
	err = a.db.QueryRow("SELECT code FROM team WHERE id=?", slot).Scan(&code)
	if errors.Is(err, sql.ErrNoRows) {
		return "-", epoch, 0
	}
	if err != nil {
		return "", epoch, 0
	}
	if phase == "running" && a.socketExists(slot, "vm/display") && a.socketExists(slot, "vm/serial") {
		open = 1
	}
	return digest(a.key + "/network/" + code), epoch, open
}

func (a *app) maintainNetworks() {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for range tick.C {
		for i := range a.labs {
			slot := i + 1
			sent := time.Now()
			owner, epoch, open := a.networkState(slot)
			if owner == "" {
				continue
			}
			ctx, cancel := context.WithDeadline(context.Background(), sent.Add(300*time.Millisecond))
			c, err := dialSocket(ctx, a.socket(slot, "network/lease"))
			cancel()
			if err != nil {
				// Without renewal, the kernel blocks both directions.
				continue
			}
			c.SetWriteDeadline(sent.Add(300 * time.Millisecond))
			fmt.Fprintf(c, "%s %d %d %d\n", owner, epoch, open, sent.UnixMilli())
			c.Close()
		}
	}
}
