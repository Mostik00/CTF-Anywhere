package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Mostik00/CTF-Anywhere/internal/guest"
)

type medium struct {
	Kind, SHA string
	Bytes     int64
	Source    *source
	Resources guest.Resources
	Limit     guest.Resources
	FixedRAM  int
}

func (a *app) sizeMedium(m *medium) {
	practice := a.networkEpoch != nil
	m.Limit = guest.HostLimit(practice)
	m.FixedRAM = guest.FixedRAM(practice)
}

func (a *app) medium() (*medium, error) {
	var m medium
	e := a.db.QueryRow("SELECT kind,sha,bytes,cpu,ram FROM media JOIN vm_resources USING(id) WHERE id=1").Scan(&m.Kind, &m.SHA, &m.Bytes, &m.Resources.CPU, &m.Resources.RAM)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	a.sizeMedium(&m)
	var src source
	e = a.db.QueryRow("SELECT kind,sha,cpu,ram FROM media_source WHERE id=1").Scan(&src.Kind, &src.SHA, &src.CPU, &src.RAM)
	if errors.Is(e, sql.ErrNoRows) {
		return &m, nil
	}
	m.Source = &src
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
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload+65536)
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
	src, name, err := importAppliance(parts, part, f)
	if err != nil {
		fail(400, err.Error())
		return
	}
	n, err := f.Seek(0, io.SeekCurrent)
	if err != nil || n > maxUpload {
		fail(413, "Image exceeds 4 GiB")
		return
	}
	head := make([]byte, 65536)
	read, _ := f.ReadAt(head, 0)
	kind := format(name, head[:read], n)
	m := medium{Kind: kind, SHA: src.SHA, Bytes: n}
	if kind == "" {
		driver := diskFormat(name, head[:read])
		if driver == "" {
			fail(400, "Unsupported image. Use ISO, QCOW2, raw, OVA, OVF with disk, single-file sparse VMDK or standalone VDI.")
			return
		}
		ctx, cancel := context.WithDeadline(r.Context(), deadline)
		defer cancel()
		if err = convert(ctx, f, driver, n); err != nil {
			fail(422, err.Error())
			return
		}
		h := sha256.New()
		length, e := io.Copy(h, io.NewSectionReader(f, 0, maxUpload+1))
		read, _ = f.ReadAt(head, 0)
		if e != nil || length > maxUpload || format("lab.qcow2", head[:read], length) != "qcow2" {
			fail(422, "Invalid conversion output")
			return
		}
		m = medium{Kind: "qcow2", SHA: hex.EncodeToString(h.Sum(nil)), Bytes: length, Source: src}
	}
	if f.Sync() != nil || f.Close() != nil {
		fail(507, "Cannot save disk")
		return
	}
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
	a.sizeMedium(&m)
	if err = a.db.QueryRow("SELECT cpu,ram FROM vm_resources WHERE id=1").Scan(&m.Resources.CPU, &m.Resources.RAM); err != nil {
		fail(500, "Cannot read VM resources")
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
	if _, err = tx.Exec("DELETE FROM media_source"); err != nil {
		fail(500, "Cannot clear source")
		return
	}
	if m.Source != nil {
		if _, err = tx.Exec("INSERT INTO media_source VALUES(1,?,?,?,?)", src.Kind, src.SHA, src.CPU, src.RAM); err != nil {
			fail(500, "Cannot save source")
			return
		}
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
		url += "?kind=" + m.Kind + "&sha=" + m.SHA + fmt.Sprintf("&cpu=%d&ram=%d", m.Resources.CPU, m.Resources.RAM)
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
