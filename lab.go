package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"
)

type boardState struct {
	Lights int
	Flag   string
}

func flip(lights, cell int) int {
	lights ^= 1 << cell
	if cell%3 > 0 {
		lights ^= 1 << (cell - 1)
	}
	if cell%3 < 2 {
		lights ^= 1 << (cell + 1)
	}
	if cell >= 3 {
		lights ^= 1 << (cell - 3)
	}
	if cell < 6 {
		lights ^= 1 << (cell + 3)
	}
	return lights
}

// Scramble by making legal moves from the solved board, so every board is solvable.
func scramble() int {
	var b [2]byte
	for {
		if _, err := rand.Read(b[:]); err != nil {
			panic(err)
		}
		bits := int(b[0]) | int(b[1])<<8
		lights := 0
		for i := 0; i < 9; i++ {
			if bits&(1<<i) != 0 {
				lights = flip(lights, i)
			}
		}
		if lights != 0 {
			return lights
		}
	}
}

// One trusted puzzle process per team. The portal alone holds the flags.
func newBoard() http.Handler {
	var mu sync.Mutex
	lights := scramble()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { fmt.Fprintln(w, "ok") })
	mux.HandleFunc("POST /board", func(w http.ResponseWriter, r *http.Request) {
		n, err := strconv.Atoi(r.URL.Query().Get("cell"))
		if err != nil || n < -2 || n > 8 {
			http.Error(w, "invalid move", 400)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch {
		case n == -2:
			lights = scramble()
		case n >= 0 && lights != 0:
			lights = flip(lights, n)
		}
		json.NewEncoder(w).Encode(lights)
	})
	return mux
}

var labClient = &http.Client{Timeout: 1500 * time.Millisecond, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func getBoard(addr string, cell int) (boardState, error) {
	var lights int
	if cell < -2 || cell > 8 {
		return boardState{}, errors.New("invalid move")
	}
	res, err := labClient.Post(addr+"/board?cell="+strconv.Itoa(cell), "application/json", nil)
	if err != nil {
		return boardState{}, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || json.NewDecoder(res.Body).Decode(&lights) != nil || lights < 0 || lights > 511 {
		return boardState{}, errors.New("invalid lab response")
	}
	return boardState{Lights: lights}, nil
}
