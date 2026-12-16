package main

import (
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"strings"

	"github.com/Mostik00/CTF-Anywhere/internal/guest"
)

type bucket struct {
	until int64
	hits  int
}
type input struct {
	Code, Name, Title, Body, Flag string
	Minutes, Points, ID, Cell     int
	CPU, RAM                      int
	PublicKey                     string
}
type team struct {
	ID, Rank     int
	Name, Code   string
	Score, Count int
}
type challenge struct {
	ID, Points            int
	Title, Category, Body string
	Solved                bool
}
type view struct {
	Me         int
	Phase      string
	Left       int64
	Teams      []team
	Challenges []challenge
	LabCap     int
	Mode       string
	Workspace  bool
	VMWorker   bool
	Media      *medium
	VMState    string
	Network    bool
	LabAddress string
	Networks   []networkView
}

func (a *app) event() (string, int64, error) {
	var phase string
	var clock int64
	err := a.db.QueryRow("SELECT phase,clock FROM event").Scan(&phase, &clock)
	if phase == "running" {
		clock -= a.now()
		if clock <= 0 {
			return "ended", 0, err
		}
	}
	return phase, clock, err
}

func (a *app) snapshot(me int, phase string, left int64, session string) (view, error) {
	v := view{Me: me, Phase: phase, Left: left, Teams: []team{}, Challenges: []challenge{}, LabCap: len(a.labs)}
	slot := max(1, me)
	v.Network = a.networkEpoch != nil
	if v.Network && phase != "ended" {
		var err error
		v.Networks, err = a.networkViews(me, session)
		if err != nil {
			return v, err
		}
	}
	if v.Network && me > 0 && me <= len(a.targets) && phase == "running" {
		v.LabAddress = a.targets[me-1]
	}
	v.Mode = a.mode()
	v.Workspace = v.Mode == "interactive" && a.socketExists(slot, "kali/shell")
	v.VMWorker = a.socketExists(slot, "vm/control")
	if me == 0 || phase != "lobby" {
		m, err := a.medium()
		if err != nil {
			return v, err
		}
		v.Media = m
	}
	if me > 0 && v.Media != nil && v.VMWorker {
		v.VMState = a.vmState(me)
	}
	rows, err := a.db.Query(`SELECT t.id,t.name,t.code,coalesce(sum(c.points),0),count(c.id),
 rank() OVER (ORDER BY coalesce(sum(c.points),0) DESC,max(s.solved))
 FROM team t LEFT JOIN solve s ON s.team=t.id LEFT JOIN challenge c ON s.challenge=c.id
 GROUP BY t.id ORDER BY 4 DESC,max(s.solved),t.id`)
	if err != nil {
		return v, err
	}
	defer rows.Close()
	for rows.Next() {
		var t team
		if err = rows.Scan(&t.ID, &t.Name, &t.Code, &t.Score, &t.Count, &t.Rank); err != nil {
			return v, err
		}
		if me != 0 {
			t.Code = ""
		}
		v.Teams = append(v.Teams, t)
	}
	if err = rows.Err(); err != nil {
		return v, err
	}
	rows, err = a.db.Query(`SELECT c.id,c.title,c.category,c.body,c.points, s.team IS NOT NULL
 FROM challenge c LEFT JOIN solve s ON c.id=s.challenge AND s.team=? ORDER BY points,c.id`, me)
	if err != nil {
		return v, err
	}
	defer rows.Close()
	for rows.Next() {
		var c challenge
		if err = rows.Scan(&c.ID, &c.Title, &c.Category, &c.Body, &c.Points, &c.Solved); err != nil {
			return v, err
		}
		if c.ID == -1 && len(a.labs) == 0 {
			continue
		}
		if phase == "lobby" && me != 0 {
			c.Body = ""
		}
		v.Challenges = append(v.Challenges, c)
	}
	return v, rows.Err()
}

func (a *app) limited(key string, n int) bool {
	now := a.now()
	b := a.limits[key]
	if now >= b.until {
		for k, v := range a.limits {
			if now >= v.until {
				delete(a.limits, k)
			}
		}
		b = bucket{until: now + 60}
	}
	b.hits++
	a.limits[key] = b
	return b.hits > n
}

func (a *app) api(w http.ResponseWriter, r *http.Request) {
	fail := func(code int, msg string) { http.Error(w, msg, code) }
	internal := func(err error) bool {
		if err != nil {
			log.Printf("Request failed: %v", err)
			fail(500, "Storage unavailable")
			return true
		}
		return false
	}
	reply := func(v any) { w.Header().Set("Content-Type", "application/json"); json.NewEncoder(w).Encode(v) }
	if !a.allowed(r) {
		fail(403, "Open the configured site address")
		return
	}
	var in input
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&in) != nil {
		fail(400, "Invalid input")
		return
	}
	action := r.PathValue("action")
	a.mu.Lock()
	defer a.mu.Unlock()
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	cookie := http.Cookie{Name: "ctfa", Path: "/", Secure: a.origin != "", HttpOnly: true, SameSite: http.SameSiteStrictMode}
	if cookie.Secure {
		cookie.Name = "__Host-ctfa"
	}
	var me int
	if action == "login" {
		if a.limited("login"+host, 40) {
			fail(429, "Wait a minute before trying again")
			return
		}
		code := strings.TrimSpace(in.Code)
		if subtle.ConstantTimeCompare([]byte(code), []byte(a.key)) != 1 {
			err := a.db.QueryRow("SELECT id FROM team WHERE code=?", code).Scan(&me)
			if errors.Is(err, sql.ErrNoRows) {
				fail(401, "Check your team code or organizer key")
				return
			}
			if internal(err) {
				return
			}
		}
		cookie.Value = token(32)
		if _, err := a.db.Exec("DELETE FROM session WHERE expires<=?", a.now()); internal(err) {
			return
		}
		if _, err := a.db.Exec("INSERT INTO session VALUES(?,?,?)", digest(cookie.Value), me, a.now()+43200); internal(err) {
			return
		}
		http.SetCookie(w, &cookie)
		reply(true)
		return
	}
	c, err := r.Cookie(cookie.Name)
	if err != nil {
		fail(401, "Sign in to continue")
		return
	}
	err = a.db.QueryRow("SELECT team FROM session WHERE hash=? AND expires>?", digest(c.Value), a.now()).Scan(&me)
	if errors.Is(err, sql.ErrNoRows) {
		fail(401, "Session ended. Sign in again.")
		return
	}
	if internal(err) {
		return
	}
	phase, left, err := a.event()
	if internal(err) {
		return
	}
	switch action {
	case "invite", "cancelInvites", "enroll", "revoke", "isolate", "restore":
		out, status, err := a.networkAction(action, me, digest(c.Value), phase, in)
		if internal(err) {
			return
		}
		if status != 200 {
			fail(status, out.(string))
			return
		}
		reply(out)
		return
	case "ticket":
		if a.networkEpoch != nil {
			fail(403, "Browser consoles are disabled during network practice")
			return
		}
		if me <= 0 || me > len(a.labs) || phase != "running" {
			fail(403, "Join a team during play to use the console")
			return
		}
		path := endpoint(in.Name)
		if path == "" {
			fail(400, "Unknown console")
			return
		}
		if !a.socketExists(me, path) {
			fail(503, "Console unavailable. Check the worker or start the VM.")
			return
		}
		if a.limited("ticket"+c.Value, 20) {
			fail(429, "Too many connections. Wait a minute.")
			return
		}
		reply(a.issue(me, digest(c.Value), in.Name))
		return
	case "boot", "shutdown", "reset":
		if phase != "running" || me <= 0 || me > len(a.labs) {
			fail(403, "Only teams in a running event can manage their VM")
			return
		}
		m, err := a.medium()
		if internal(err) {
			return
		}
		if m == nil || !a.socketExists(me, "vm/control") {
			fail(409, "No VM lab available")
			return
		}
		if a.limited("vm"+c.Value, 8) {
			fail(429, "Wait a minute before changing the VM again")
			return
		}
		if a.networkEpoch != nil && action != "boot" {
			a.networkEpoch[me]++
		}
		if _, err := a.vm(me, action, m); err != nil {
			fail(503, "VM worker unavailable. Check the lab and try again.")
			return
		}
	case "logout":
		if _, err = a.db.Exec("DELETE FROM session WHERE hash=?", digest(c.Value)); internal(err) {
			return
		}
		cookie.MaxAge = -1
		http.SetCookie(w, &cookie)
	case "state":
		v, err := a.snapshot(me, phase, left, digest(c.Value))
		if !internal(err) {
			reply(v)
		}
		return
	case "submit", "lab":
		if me == 0 || phase != "running" {
			fail(403, "Player access requires a running event")
			return
		}
		if action == "lab" {
			if me > len(a.labs) {
				fail(404, "No lab assigned")
				return
			}
			result, err := getBoard(a.labs[me-1], in.Cell)
			if err != nil {
				fail(503, "Lab unavailable. Try again shortly.")
				return
			}
			if result.Lights == 0 {
				if internal(a.db.QueryRow("SELECT flag FROM team WHERE id=?", me).Scan(&result.Flag)) {
					return
				}
			}
			reply(result)
			return
		}
		if a.limited("flag"+c.Value, 30) {
			fail(429, "Too many attempts. Try in one minute.")
			return
		}
		var answer string
		if in.ID == -1 && me <= len(a.labs) {
			err = a.db.QueryRow("SELECT flag FROM team WHERE id=?", me).Scan(&answer)
			answer = digest(answer)
		} else {
			err = a.db.QueryRow("SELECT answer FROM challenge WHERE id=? AND (id>0 OR id=-2)", in.ID).Scan(&answer)
		}
		if errors.Is(err, sql.ErrNoRows) {
			fail(404, "Unknown challenge")
			return
		}
		if internal(err) {
			return
		}
		if subtle.ConstantTimeCompare([]byte(answer), []byte(digest(strings.TrimSpace(in.Flag)))) != 1 {
			fail(400, "Incorrect flag. Try again.")
			return
		}
		result, err := a.db.Exec("INSERT OR IGNORE INTO solve VALUES(?,?,?)", me, in.ID, a.now())
		if internal(err) {
			return
		}
		if n, _ := result.RowsAffected(); n == 0 {
			fail(409, "Already solved by your team")
			return
		}
	default:
		if me != 0 {
			fail(403, "Organizer access required")
			return
		}
		switch action {
		case "resources":
			if (phase != "lobby" && phase != "paused") || a.uploading {
				fail(409, "Edit resources in the lobby or while paused, after the upload finishes")
				return
			}
			m, err := a.medium()
			if internal(err) {
				return
			}
			if m == nil || a.mediaDir == "" || len(a.labs) == 0 {
				fail(409, "Import a VM lab first")
				return
			}
			m.Resources = guest.Resources{CPU: in.CPU, RAM: in.RAM}
			if !m.Resources.Fits(m.Limit) {
				fail(400, "Choose CPU and RAM within the available limits")
				return
			}
			for i := range a.labs {
				if status, err := a.vm(i+1, "check", m); err != nil || status != "ready" {
					fail(409, "Both VM workers must be online, powered off and able to fit these settings")
					return
				}
			}
			if _, err = a.db.Exec("UPDATE vm_resources SET cpu=?,ram=? WHERE id=1", in.CPU, in.RAM); internal(err) {
				return
			}
		case "rotate":
			if phase == "ended" || in.ID <= 0 {
				fail(409, "Cannot change this code")
				return
			}
			tx, err := a.db.Begin()
			if internal(err) {
				return
			}
			defer tx.Rollback()
			result, err := tx.Exec("UPDATE team SET code=? WHERE id=?", token(8), in.ID)
			if internal(err) {
				return
			}
			if n, _ := result.RowsAffected(); n != 1 {
				fail(404, "Unknown team")
				return
			}
			if _, err = tx.Exec("DELETE FROM session WHERE team=?", in.ID); internal(err) {
				return
			}
			if internal(clearNetwork(tx, in.ID, a.now())) {
				return
			}
			if internal(tx.Commit()) {
				return
			}
			for g, cancel := range a.consoles.active {
				if g.team == in.ID {
					cancel()
				}
			}
		case "team":
			name := strings.TrimSpace(in.Name)
			if phase != "lobby" || len(name) < 1 || len(name) > 48 {
				fail(400, "Enter a team name in the lobby (up to 48 bytes)")
				return
			}
			var count int
			if internal(a.db.QueryRow("SELECT count(*) FROM team").Scan(&count)) {
				return
			}
			if len(a.labs) > 0 && count >= len(a.labs) {
				fail(409, "All lab slots are assigned")
				return
			}
			result, err := a.db.Exec("INSERT OR IGNORE INTO team(name,code,flag) VALUES(?,?,?)", name, token(8), "CTF{"+token(12)+"}")
			if internal(err) {
				return
			}
			if n, _ := result.RowsAffected(); n == 0 {
				fail(409, "Team name already taken")
				return
			}
		case "challenge":
			title, body, flag := strings.TrimSpace(in.Title), strings.TrimSpace(in.Body), strings.TrimSpace(in.Flag)
			if phase != "lobby" || title == "" || len(title) > 100 || body == "" || len(body) > 4000 || flag == "" || len(flag) > 256 || in.Points < 1 || in.Points > 10000 {
				fail(400, "Check challenge details and points")
				return
			}
			result, err := a.db.Exec("INSERT OR IGNORE INTO challenge(title,category,body,points,answer) VALUES(?,?,?,?,?)", title, "Custom", body, in.Points, digest(flag))
			if internal(err) {
				return
			}
			if n, _ := result.RowsAffected(); n == 0 {
				fail(409, "Choose another title")
				return
			}
		case "start", "pause", "resume", "end":
			switch {
			case action == "start" && phase == "lobby" && in.Minutes >= 1 && in.Minutes <= 600:
				if a.uploading {
					fail(409, "Wait for the lab upload to finish")
					return
				}
				m, err := a.medium()
				if internal(err) {
					return
				}
				var count int
				if internal(a.db.QueryRow("SELECT count(*) FROM team").Scan(&count)) {
					return
				}
				if count == 0 {
					fail(400, "Create a team first")
					return
				}
				if m != nil {
					if !m.Resources.Fits(m.Limit) {
						fail(409, "Saved VM resources exceed this host's two-team budget. Check VM resources before starting.")
						return
					}
					for slot := 1; slot <= count; slot++ {
						if status, err := a.vm(slot, "check", m); err != nil || status != "ready" {
							fail(503, "Check the VM workers and guest resource limits before starting")
							return
						}
					}
				}
				phase = "running"
				left = a.now() + int64(in.Minutes)*60
			case action == "pause" && phase == "running":
				phase = "paused"
			case action == "resume" && phase == "paused":
				phase = "running"
				left += a.now()
			case action == "end" && (phase == "running" || phase == "paused"):
				phase = "ended"
				left = 0
			default:
				fail(409, "Action unavailable. Check the event status.")
				return
			}
			if _, err = a.db.Exec("UPDATE event SET phase=?,clock=?", phase, left); internal(err) {
				return
			}
			if phase != "running" {
				a.consoles.revoke()
				if a.networkEpoch != nil {
					for i := range a.labs {
						a.networkEpoch[i+1]++
					}
				}
			}
		default:
			fail(404, "Unknown action")
			return
		}
	}
	reply(true)
}
