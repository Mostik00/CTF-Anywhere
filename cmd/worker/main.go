// This worker runs in a dedicated, offline container. It has no runtime API.
package main

import (
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"time"

	"github.com/creack/pty"
)

func listen(path string) net.Listener {
	_ = os.Remove(path)
	l, e := net.Listen("unix", path)
	if e != nil {
		log.Fatal(e)
	}
	return l
}

func serve(path string, limit int, fn func(net.Conn)) {
	l := listen(path)
	slots := make(chan struct{}, limit)
	for {
		c, e := l.Accept()
		if e != nil {
			log.Fatal(e)
		}
		select {
		case slots <- struct{}{}:
			go func() { defer func() { <-slots }(); defer c.Close(); fn(c) }()
		default:
			c.Close()
		}
	}
}

func bridge(c net.Conn, p io.ReadWriter) {
	done := make(chan struct{}, 2)
	go func() { io.Copy(p, c); done <- struct{}{} }()
	go func() { io.Copy(c, p); done <- struct{}{} }()
	<-done
}

func shell(c net.Conn) {
	cmd := exec.Command("/bin/bash", "--noprofile", "--norc", "-i")
	cmd.Dir = "/home/team"
	cmd.Env = []string{"HOME=/home/team", "PATH=/usr/local/bin:/usr/bin:/bin", "TERM=xterm-256color", "LANG=C.UTF-8", "HISTFILE=/dev/null", "PS1=team@kali:\\w$ "}
	pt, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 24, Cols: 90})
	if err != nil {
		fmt.Fprintln(c, "Cannot open PTY")
		return
	}
	fmt.Fprint(c, "Kali Linux  /  Offline team workspace\r\nRun lab tools for available commands, lab for the board or lab web / for your VM.\r\n")
	bridge(c, pt)
	pt.Close()
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "workspace" {
		serve("/links/shell", 3, shell)
	} else if len(os.Args) > 1 && os.Args[1] == "vm" {
		runVM()
	} else if len(os.Args) > 1 && os.Args[1] == "convert" {
		runConverter()
	} else {
		if err := lab(os.Args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
}

func forward(c net.Conn) {
	upstream, err := net.DialTimeout("tcp", "127.0.0.1:8080", 2*time.Second)
	if err != nil {
		return
	}
	defer upstream.Close()
	_ = c.SetDeadline(time.Now().Add(30 * time.Second))
	bridge(c, upstream)
}
