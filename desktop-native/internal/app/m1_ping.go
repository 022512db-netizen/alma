package app

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// The herdr "needs input" ping starts when its dot mounts, as the
// .herdr-blocked-ping span does under React's keys. Element identity here
// is positional: a sibling icon coming or going (the muted mark beside a
// row's status) moved the dot to a new identity and its four pulses
// started over. m1PingStart keys the start by the caller's stable id
// instead: an id rendered in the previous build keeps its start, and one
// that was not (the dot left, or its status was not blocked) starts anew.

// m1PingBook is a window's ping starts by id, with the builds it saw.
type m1PingBook struct {
	cur, prev time.Time // this build's clock and the one before it
	ids       map[string]m1PingSeen
}

type m1PingSeen struct{ start, seen time.Time }

type m1PingBookKey struct{}

// m1PingStart is when the ping of the dot id started, now if it mounts in
// this build.
func m1PingStart(c *ui.Context, id string) time.Time {
	bk := ui.Local(c.Root(), m1PingBookKey{}, func() *m1PingBook { return &m1PingBook{ids: map[string]m1PingSeen{}} })
	return (*bk).start(id, c.Now())
}

func (b *m1PingBook) start(id string, now time.Time) time.Time {
	if !now.Equal(b.cur) {
		b.prev, b.cur = b.cur, now
		for k, s := range b.ids { // drop dots gone for a whole build
			if s.seen.Before(b.prev) {
				delete(b.ids, k)
			}
		}
	}
	s, ok := b.ids[id]
	if !ok || (!s.seen.Equal(b.prev) && !s.seen.Equal(b.cur)) {
		s.start = now
	}
	s.seen = now
	b.ids[id] = s
	return s.start
}
