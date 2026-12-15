package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// The only upstreams available in the shell are fixed per-team Unix sockets.
func lab(args []string) error {
	if len(args) > 0 && args[0] == "tools" {
		fmt.Println(`Team workspace | Offline tools
  Scripts & data   python3 (Pillow), jq, sqlite3, bc
  File inspection  file, strings, xxd, readelf, objdump, sha256sum, base64
  Text & editing   rg, grep, gawk, sed, less, nano, vi, tree
  Archives         7z, zip, unzip, tar, gzip, bzip2, xz, zstd
  Team lab         lab (puzzle board), lab web / (guest HTTP)

Try: printf 'SGVsbG8K' | base64 -d
Files in /home/team are shared by your team until the workspace restarts.
No sudo, package downloads or general network access.`)
		return nil
	}
	web := len(args) > 0 && args[0] == "web"
	path := "/board/puzzle"
	if web {
		path = "/guest/http"
	}
	d := net.Dialer{Timeout: 2 * time.Second}
	client := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return d.DialContext(ctx, "unix", path) }}}
	if web {
		uri := "/"
		if len(args) > 1 {
			uri = args[1]
		}
		if !strings.HasPrefix(uri, "/") {
			return errors.New("Usage: lab web /path")
		}
		res, e := client.Get("http://lab" + uri)
		if e != nil {
			return errors.New("VM web service unavailable. Start your VM and wait for HTTP on guest port 80.")
		}
		defer res.Body.Close()
		fmt.Println(res.Status)
		_, e = io.Copy(os.Stdout, io.LimitReader(res.Body, 1<<20))
		fmt.Println()
		return e
	}
	cell := -1
	if len(args) > 0 {
		n, err := strconv.Atoi(args[0])
		if err != nil || n < 1 || n > 9 {
			return errors.New("Usage: lab | lab 1..9 | lab web /path | lab tools")
		}
		cell = n - 1
	}
	res, e := client.Post("http://board/board?cell="+strconv.Itoa(cell), "application/json", nil)
	if e != nil {
		return errors.New("Board unavailable")
	}
	defer res.Body.Close()
	var lights int
	if res.StatusCode != 200 || json.NewDecoder(res.Body).Decode(&lights) != nil {
		return errors.New("Board unavailable")
	}
	fmt.Println("Lights out   * on   . off")
	for i := 0; i < 9; i++ {
		ch := "."
		if lights&(1<<i) != 0 {
			ch = "*"
		}
		fmt.Printf(" %d %s  ", i+1, ch)
		if i%3 == 2 {
			fmt.Println()
		}
	}
	if lights == 0 {
		fmt.Println("Solved! Open Lights out in Challenges to collect your flag.")
	} else {
		fmt.Println("Type lab 5 to tap the center.")
	}
	return nil
}
