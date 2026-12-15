package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type medium struct {
	Kind, SHA string
	Bytes     int64
}

func (a *app) medium() (*medium, error) {
	var m medium
	e := a.db.QueryRow("SELECT kind,sha,bytes FROM media WHERE id=1").Scan(&m.Kind, &m.SHA, &m.Bytes)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, nil
	}
	return &m, e
}

// An explicit format is mandatory. Only standalone, unencrypted disks are accepted.
// These header checks are compatibility checks, never a trust decision.
func format(name string, b []byte, size int64) string {
	if len(b) < 512 {
		return ""
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".iso":
		if len(b) >= 32774 && string(b[32769:32774]) == "CD001" && size%2048 == 0 {
			return "iso"
		}
	case ".raw", ".img":
		if b[510] == 0x55 && b[511] == 0xaa && size%512 == 0 {
			return "raw"
		}
	case ".qcow2":
		u := binary.BigEndian
		v := u.Uint32(b[4:])
		if string(b[:4]) == "QFI\xfb" && (v == 2 || v == 3) && u.Uint64(b[8:]) == 0 && u.Uint32(b[16:]) == 0 &&
			u.Uint32(b[32:]) == 0 && u.Uint64(b[24:]) > 0 && u.Uint64(b[24:]) <= 32<<30 && (v == 2 || u.Uint64(b[72:]) == 0) {
			return "qcow2"
		}
	}
	return ""
}

func (a *app) organizer(r *http.Request) bool {
	name := "ctfa"
	if a.origin != "" {
		name = "__Host-ctfa"
	}
	c, e := r.Cookie(name)
	if e != nil {
		return false
	}
	var id int
	return a.db.QueryRow("SELECT team FROM session WHERE hash=? AND expires>?", digest(c.Value), a.now()).Scan(&id) == nil && id == 0
}

func (a *app) upload(w http.ResponseWriter, r *http.Request) {
	fail := func(code int, msg string) { http.Error(w, msg, code) }
	if !a.sameOrigin(r) || !a.organizer(r) {
		fail(403, "Organizer access required")
		return
	}
	if a.mediaDir == "" {
		fail(409, "Enable the labs deployment first")
		return
	}
	a.mu.Lock()
	phase, _, e := a.event()
	if phase != "lobby" || e != nil || a.uploading {
		a.mu.Unlock()
		fail(409, "Import one image at a time in the lobby")
		return
	}
	a.uploading = true
	a.mu.Unlock()
	defer func() { a.mu.Lock(); a.uploading = false; a.mu.Unlock() }()
	// Stream directly to an event-only volume without buffering the disk in RAM.
	deadline := time.Now().Add(30 * time.Minute)
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(deadline)
	_ = rc.SetWriteDeadline(deadline)
	const limit = 4 << 30
	r.Body = http.MaxBytesReader(w, r.Body, limit+65536)
	parts, err := r.MultipartReader()
	if err != nil {
		fail(400, "Expected a lab package")
		return
	}
	meta, err := parts.NextPart()
	if err != nil || meta.FormName() != "challenge" {
		fail(400, "Missing challenge details")
		return
	}
	var in input
	if json.NewDecoder(io.LimitReader(meta, 8192)).Decode(&in) != nil {
		fail(400, "Invalid details")
		return
	}
	title, body, flag := strings.TrimSpace(in.Title), strings.TrimSpace(in.Body), strings.TrimSpace(in.Flag)
	if title == "" || len(title) > 100 || body == "" || len(body) > 4000 || flag == "" || len(flag) > 256 || in.Points < 1 || in.Points > 10000 {
		fail(400, "Check title, task, answer and points")
		return
	}
	part, err := parts.NextPart()
	if err != nil || part.FormName() != "image" {
		fail(400, "Choose a lab image")
		return
	}
	f, err := os.CreateTemp(a.mediaDir, ".upload-")
	if err != nil {
		fail(507, "Cannot write the media volume")
		return
	}
	defer os.Remove(f.Name())
	defer f.Close()
	head, err := io.ReadAll(io.LimitReader(part, 65536))
	if err != nil {
		fail(400, "Cannot read image")
		return
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(io.MultiReader(bytes.NewReader(head), part), limit+1))
	if n > limit {
		fail(413, "Image exceeds 4 GiB")
		return
	}
	if err != nil || f.Sync() != nil || f.Close() != nil {
		fail(507, "Upload interrupted or disk full")
		return
	}
	kind := format(part.FileName(), head, n)
	if kind == "" {
		fail(400, "Expected a live ISO, a standalone QCOW2 or a bootable raw disk")
		return
	}
	m := medium{kind, hex.EncodeToString(h.Sum(nil)), n}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.organizer(r) {
		fail(403, "Session expired")
		return
	}
	old, err := a.medium()
	if err != nil {
		fail(500, "Cannot read lab metadata")
		return
	}
	tx, err := a.db.Begin()
	if err != nil {
		fail(500, "Storage unavailable")
		return
	}
	defer tx.Rollback()
	_, err = tx.Exec(`INSERT INTO challenge VALUES(-2,?,'VM lab',?,?,?)
 ON CONFLICT(id) DO UPDATE SET title=excluded.title,body=excluded.body,points=excluded.points,answer=excluded.answer`, title, body, in.Points, digest(flag))
	if err != nil {
		fail(409, "Choose another challenge title")
		return
	}
	if _, err = tx.Exec("INSERT OR REPLACE INTO media VALUES(1,?,?,?)", m.Kind, m.SHA, m.Bytes); err != nil {
		fail(500, "Cannot save lab")
		return
	}
	if os.Rename(f.Name(), filepath.Join(a.mediaDir, m.SHA)) != nil {
		fail(507, "Cannot save image")
		return
	}
	if tx.Commit() != nil {
		fail(500, "Cannot commit lab")
		return
	}
	if old != nil && old.SHA != m.SHA && len(old.SHA) == 64 && filepath.Base(old.SHA) == old.SHA {
		_ = os.Remove(filepath.Join(a.mediaDir, old.SHA))
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(m)
}

func (a *app) vm(slot int, action string, m *medium) (string, error) {
	path := a.socket(slot, "vm/control")
	client := http.Client{Timeout: 500 * time.Millisecond, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return dialSocket(ctx, path) }}}
	url := "http://worker/" + action
	if m != nil {
		url += "?kind=" + m.Kind + "&sha=" + m.SHA
	}
	res, err := client.Post(url, "application/json", nil)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", errors.New("worker rejected action")
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 64))
	return string(b), err
}

func (a *app) vmState(slot int) string {
	s, e := a.vm(slot, "state", nil)
	if e != nil {
		return "offline"
	}
	return s
}

func (a *app) maintainVMs() {
	for {
		time.Sleep(3 * time.Second)
		phase, _, err := a.event()
		if err != nil {
			continue
		}
		action := "lease"
		if phase == "ended" || phase == "lobby" {
			action = "shutdown"
		}
		for i := range a.labs {
			_, _ = a.vm(i+1, action, nil)
		}
	}
}
