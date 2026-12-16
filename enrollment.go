package main

import (
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode"

	"github.com/Mostik00/CTF-Anywhere/internal/labnet"
)

type networkView struct {
	Limits                                      *labnet.Limits `json:",omitempty"`
	Drops                                       *labnet.Drops  `json:",omitempty"`
	Team                                        int
	Pending                                     int
	Online, Isolated, Emergency, Open, WebReply bool
	Devices                                     []deviceView
}
type deviceView struct {
	ID                    int
	Name                  string
	Mine, Applied, Recent bool
}
type profile struct{ Address, Server, Target, Endpoint string }

func clearNetwork(db interface {
	Exec(string, ...any) (sql.Result, error)
}, team int, now int64) error {
	if _, err := db.Exec("DELETE FROM enrollment WHERE team=?", team); err != nil {
		return err
	}
	_, err := db.Exec("UPDATE device SET revoked=? WHERE team=? AND revoked IS NULL", now, team)
	return err
}
func (l *linkState) online() bool { return l.status.Server != "" && time.Since(l.seen) < 3*time.Second }

func (a *app) networkViews(me int, session string) ([]networkView, error) {
	var views []networkView
	for i, link := range a.links {
		team := i + 1
		if me != 0 && me != team {
			continue
		}
		global, blocked, err := a.blocked(team)
		if err != nil {
			return nil, err
		}
		v := networkView{Team: team, Emergency: global, Isolated: blocked, Online: link.online(), Devices: []deviceView{}}
		if me == 0 {
			if v.Online {
				v.Limits = &link.status.Limits
				v.Drops = &link.status.Drops
			}
			if err := a.db.QueryRow("SELECT count(*) FROM enrollment WHERE team=? AND expires>?", team, a.now()).Scan(&v.Pending); err != nil {
				return nil, err
			}
		}
		v.Open = v.Online && !global && !blocked && link.applied.Open && link.applied.Epoch == a.networkEpoch[team]
		v.WebReply = v.Open && link.status.WebReply
		rows, err := a.db.Query("SELECT id,slot,name,public,session=? FROM device WHERE team=? AND revoked IS NULL ORDER BY slot", session, team)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var d deviceView
			var slot int
			var key string
			if err = rows.Scan(&d.ID, &slot, &d.Name, &key, &d.Mine); err != nil {
				rows.Close()
				return nil, err
			}
			d.Applied = v.Online && link.applied.Keys[slot-1] == key
			last := link.status.Handshakes[slot-1]
			d.Recent = d.Applied && last > 0 && last <= a.now() && a.now()-last < 180
			v.Devices = append(v.Devices, d)
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return nil, err
		}
		views = append(views, v)
	}
	return views, nil
}

// Called with the app mutex held after the normal session and origin checks.
// A player can only enroll on their session's team. Never accept a route,
// slot, endpoint, gateway identity or private key from a player.
func (a *app) networkAction(action string, me int, session, phase string, in input) (any, int, error) {
	if a.networkEpoch == nil || phase == "ended" {
		return "Network enrollment unavailable", 409, nil
	}
	if me > 0 && action != "enroll" && action != "revoke" || me == 0 && action == "enroll" {
		return "Access denied", 403, nil
	}
	if (action == "enroll" || action == "invite") && a.limited("network"+session, 30) {
		return "Wait a minute before trying again", 429, nil
	}
	switch action {
	case "cancelInvites":
		if in.ID < 1 || in.ID > len(a.links) {
			return "Unknown team", 400, nil
		}
		_, err := a.db.Exec("DELETE FROM enrollment WHERE team=?", in.ID)
		return true, 200, err
	case "isolate", "restore":
		if in.ID < 0 || in.ID > len(a.links) {
			return "Unknown network", 400, nil
		}
		_, err := a.db.Exec("INSERT OR REPLACE INTO network_control VALUES(?,?)", in.ID, action == "isolate")
		if err == nil {
			for i := range a.links {
				if in.ID == 0 || in.ID == i+1 {
					a.networkEpoch[i+1]++
				}
			}
		}
		return true, 200, err
	case "revoke":
		result, err := a.db.Exec("UPDATE device SET revoked=? WHERE id=? AND revoked IS NULL AND (?=0 OR (team=? AND session=?))", a.now(), in.ID, me, me, session)
		if err != nil {
			return nil, 500, err
		}
		if n, _ := result.RowsAffected(); n != 1 {
			return "Device not found", 404, nil
		}
		return true, 200, nil
	}
	team := me
	if action == "invite" {
		team = in.ID
	}
	if team < 1 || team > len(a.links) || action == "enroll" && in.ID != 0 {
		return "Invalid team assignment", 400, nil
	}
	link := &a.links[team-1]
	if !link.online() {
		return "Gateway unavailable. Check the network worker.", 503, nil
	}
	global, blocked, err := a.blocked(team)
	if err != nil {
		return nil, 500, err
	}
	if global || blocked {
		return "Network isolated by organizer", 409, nil
	}
	now := a.now()
	tx, err := a.db.Begin()
	if err != nil {
		return nil, 500, err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("DELETE FROM enrollment WHERE expires<=?", now); err != nil {
		return nil, 500, err
	}
	if action == "invite" {
		var free int
		err = tx.QueryRow("SELECT 3-(SELECT count(*) FROM device WHERE team=? AND revoked IS NULL)-(SELECT count(*) FROM enrollment WHERE team=?) FROM team WHERE id=?", team, team, team).Scan(&free)
		if errors.Is(err, sql.ErrNoRows) {
			return "Create the team first", 404, nil
		}
		if err != nil {
			return nil, 500, err
		}
		if free <= 0 {
			return "Three slots reserved. Revoke a device or wait for an invitation to expire.", 409, nil
		}
		code := token(16)
		if _, err = tx.Exec("INSERT INTO enrollment VALUES(?,?,?)", digest(code), team, now+600); err != nil {
			return nil, 500, err
		}
		return code, 200, tx.Commit()
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 48 || strings.IndexFunc(name, unicode.IsControl) >= 0 || !labnet.ValidKey(in.PublicKey) || in.PublicKey == link.status.Server {
		return "Enter a device name and a valid WireGuard public key", 400, nil
	}
	result, err := tx.Exec("DELETE FROM enrollment WHERE team=? AND hash=? AND expires>?", team, digest(strings.TrimSpace(in.Code)), now)
	if err != nil {
		return nil, 500, err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return "Invitation invalid, expired or already used", 403, nil
	}
	var slot int
	err = tx.QueryRow("SELECT column1 FROM (VALUES(1),(2),(3)) WHERE column1 NOT IN (SELECT slot FROM device WHERE team=? AND revoked IS NULL) ORDER BY column1 LIMIT 1", team).Scan(&slot)
	if errors.Is(err, sql.ErrNoRows) {
		return "Team is full", 409, nil
	}
	if err != nil {
		return nil, 500, err
	}
	result, err = tx.Exec("INSERT OR IGNORE INTO device(team,slot,name,public,server,session,created) VALUES(?,?,?,?,?,?,?)", team, slot, name, in.PublicKey, link.status.Server, session, now)
	if err != nil {
		return nil, 500, err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return "Use a new public key", 409, nil
	}
	return profile{link.clients[slot-1], link.status.Server, a.targets[team-1], link.endpoint}, 200, tx.Commit()
}
