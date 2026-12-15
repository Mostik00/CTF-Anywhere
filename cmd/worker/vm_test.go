package main

import (
	"context"
	"net/http/httptest"
	"testing"
)

func TestInvalidSettingsDoNotResetRunningGuest(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	close(done)
	m := machine{state: "powered on", cancel: cancel, done: done}
	for _, query := range []string{"", "cpu=1&ram=9000", "cpu=1&ram=257", "cpu=3&ram=384", "cpu=2&ram=invalid"} {
		r := httptest.NewRequest("POST", "/reset?kind=raw&sha=0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef&"+query, nil)
		w := httptest.NewRecorder()
		m.control(w, r)
		if w.Code != 400 || ctx.Err() != nil || m.state != "powered on" {
			t.Fatalf("unsafe reset for %q: %d, state %s", query, w.Code, m.state)
		}
	}
}
