package app

import (
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestSsAtPastTimeTodayIsTomorrow(t *testing.T) {
	now := time.Date(2026, 12, 8, 16, 0, 0, 0, time.Local)
	at, ok := ssAt("2026-12-08", "15:00", now)
	if !ok || !at.Equal(time.Date(2026, 12, 9, 15, 0, 0, 0, time.Local)) {
		t.Fatalf("15:00 at 16:00: %v %v", at, ok)
	}
	at, ok = ssAt("2026-12-08", "17:30", now)
	if !ok || !at.Equal(time.Date(2026, 12, 8, 17, 30, 0, 0, time.Local)) {
		t.Fatalf("17:30 at 16:00: %v %v", at, ok)
	}
	if _, ok := ssAt("2026-12-07", "15:00", now); ok {
		t.Fatal("a past day is refused")
	}
	if _, ok := ssAt("2026-12-08", "nope", now); ok {
		t.Fatal("no time is refused")
	}
}

func TestThreadScheduledSend(t *testing.T) {
	th := &api.Thread{Metadata: []byte(`{"scheduledSend":{"text":"继续","at":1800000000000,"createdAt":1}}`)}
	s := api.ThreadScheduledSend(th)
	if s == nil || s.Text != "继续" || s.At != 1800000000000 {
		t.Fatalf("read: %+v", s)
	}
	for _, m := range []string{`{}`, `{"scheduledSend":null}`, `{"scheduledSend":{"text":"x"}}`, `[]`} {
		if api.ThreadScheduledSend(&api.Thread{Metadata: []byte(m)}) != nil {
			t.Fatalf("%s: want none", m)
		}
	}
}
