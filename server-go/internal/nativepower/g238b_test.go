package nativepower

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestG238bParked: what the native app sent while Node was up (forwarded
// to Node, so not kept as owed) is owed again after a park, and the next
// healthy child is handed it; the kill switch hands nothing.
func TestG238bParked(t *testing.T) {
	for _, kill := range []bool{false, true} {
		now := time.Unix(1000, 0)
		var sent []string
		s := &Service{
			Idle:      func() bool { return false },
			WaitReady: func(context.Context) error { return nil },
			Forward:   func(_ context.Context, b []byte) error { sent = append(sent, string(b)); return nil },
			Now:       func() time.Time { return now },
		}
		body := `{"displays":[{"id":7,"bounds":{"x":0,"y":0,"width":10,"height":10}}],"screenAccess":false,"accessibility":true,"idleSeconds":3,"focused":true}`
		r := httptest.NewRequest(http.MethodPost, Path, strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:5"
		r.Header.Set("Content-Type", "application/json")
		_ = s.post(httptest.NewRecorder(), r, []byte(body), false) // Node up: to Node
		s.Resync()
		if len(sent) != 0 {
			t.Fatalf("owed with Node up: %v", sent)
		}
		if kill {
			t.Setenv("ALMA_NODE_PARK_REARM", "1")
		}
		s.Parked()
		now = now.Add(2 * time.Second)
		s.Resync()
		if kill {
			if len(sent) != 0 {
				t.Fatalf("kill switch: %v", sent)
			}
			continue
		}
		want := `{"displays":[{"id":7,"bounds":{"x":0,"y":0,"width":10,"height":10}}],"screenAccess":false,"accessibility":true,"idleSeconds":5,"focused":true}`
		if len(sent) != 1 || sent[0] != want {
			t.Fatalf("after the park: %v\nwant %s", sent, want)
		}
		s.Resync()
		if len(sent) != 1 {
			t.Fatalf("handed twice: %v", sent)
		}
	}
}
