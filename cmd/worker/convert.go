package main

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"time"
)

const (
	inputDisk  = "/guest/input"
	outputDisk = "/guest/output"
	maxDisk    = int64(4 << 30)
)

// This service has private scratch storage and a single portal socket. It
// never mounts an event, a team's files or the live template volume.
func runConverter() {
	clearScratch()
	slots := make(chan struct{}, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /convert/{kind}", func(w http.ResponseWriter, r *http.Request) {
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			http.Error(w, "Converter busy", 503)
			return
		}
		defer clearScratch()
		convertDisk(w, r)
	})
	s := http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Minute, WriteTimeout: 30 * time.Minute}
	log.Fatal(s.Serve(listen("/links/convert")))
}

func clearScratch() {
	_ = os.Remove(inputDisk)
	_ = os.Remove(outputDisk)
}

func convertDisk(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	if (kind != "vmdk" && kind != "vdi") || r.ContentLength < 512 || r.ContentLength > maxDisk {
		http.Error(w, "Invalid source disk", 400)
		return
	}
	f, err := os.OpenFile(inputDisk, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		http.Error(w, "Converter storage unavailable", 507)
		return
	}
	n, e := io.Copy(f, io.LimitReader(r.Body, r.ContentLength))
	if err = f.Close(); e != nil || err != nil || n != r.ContentLength {
		http.Error(w, "Incomplete disk transfer", 507)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Minute)
	defer cancel()
	if !standalone(ctx, kind) {
		http.Error(w, "Expected a standalone disk up to 32 GiB virtual size", 422)
		return
	}
	cmd := exec.CommandContext(ctx, "qemu-img", "convert", "-m", "2", "-f", kind, "-O", "qcow2", inputDisk, outputDisk)
	if cmd.Run() != nil || exec.CommandContext(ctx, "qemu-img", "check", "-f", "qcow2", outputDisk).Run() != nil {
		http.Error(w, "Disk conversion failed", 422)
		return
	}
	out, e := os.Open(outputDisk)
	if e != nil {
		http.Error(w, "Output unavailable", 507)
		return
	}
	defer out.Close()
	stat, e := out.Stat()
	if e != nil || stat.Size() > maxDisk || stat.Size() < 512 {
		http.Error(w, "Converted image too large", 422)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(stat.Size(), 10))
	_, _ = io.Copy(w, out)
}

func standalone(ctx context.Context, kind string) bool {
	var info struct {
		Size      int64  `json:"virtual-size"`
		Backing   string `json:"backing-filename"`
		Encrypted bool   `json:"encrypted"`
		Specific  struct {
			Data struct {
				CreateType string `json:"create-type"`
				Extents    []struct {
					Filename string `json:"filename"`
				} `json:"extents"`
			} `json:"data"`
		} `json:"format-specific"`
	}
	b, e := exec.CommandContext(ctx, "qemu-img", "info", "-f", kind, "--output=json", inputDisk).Output()
	if e != nil || json.Unmarshal(b, &info) != nil || info.Size <= 0 || info.Size > 32<<30 || info.Backing != "" || info.Encrypted {
		return false
	}
	if kind == "vmdk" {
		d := info.Specific.Data
		return (d.CreateType == "monolithicSparse" || d.CreateType == "streamOptimized") && len(d.Extents) == 1 && d.Extents[0].Filename == inputDisk
	}
	return kind == "vdi"
}
