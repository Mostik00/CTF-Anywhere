// This file runs inside the disposable test ISO.
package main

import (
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

func main() {
	id, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		log.Fatal(err)
	}
	sample := make([]byte, 256<<10)
	http.HandleFunc("/sample", func(w http.ResponseWriter, r *http.Request) {
		w.Write(sample)
	})
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		for {
			if _, err := w.Write(id); err != nil || r.URL.Path != "/stream" {
				return
			}
			w.(http.Flusher).Flush()
			time.Sleep(200 * time.Millisecond)
		}
	})
	// Port 80 becomes available only after the negative control is listening.
	second, err := net.Listen("tcp", ":8080")
	if err != nil {
		log.Fatal(err)
	}
	go func() { log.Fatal(http.Serve(second, nil)) }()
	log.Fatal(http.ListenAndServe(":80", nil))
}
