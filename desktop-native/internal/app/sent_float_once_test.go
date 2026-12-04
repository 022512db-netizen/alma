package app

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/ledger"
)

// The sent bubble's float-in plays once (postmortem/364). It came back
// after every fix because the motion was inferred from "first drawn, under
// 4s old" and keyed by the message id, which the server's row changes when
// it takes the optimistic bubble's place. These tests go through the real
// paths — sendTo, the message_added echo (onMessage), a refetch
// (applySnapshot) — and draw the list each frame as the chat does (a
// ui.List on ts.list, keyed by ts.rowKey), and fail on any second entry
// motion, whatever brings it back.

// sfoRig is one thread with an entry fetch landed, drawn as a list of
// red bubbles (one per user message), with every frame's top of the
// first bubble recorded.
type sfoRig struct {
	t    *testing.T
	a    *App
	ts   *threadState
	tt   *ui.Tester
	tops []int
}

func newSfoRig(t *testing.T, old ...api.Message) *sfoRig {
	r := &sfoRig{t: t, a: &App{states: map[string]*threadState{}}}
	r.ts = r.a.state("t")
	r.a.applySnapshot(r.ts, &api.ThreadWithMessages{Thread: api.Thread{ID: "t"}, Messages: old}, nowMs())
	r.ts.list.Key = r.ts.rowKey // as setMessages sets it
	view := func(c *ui.Context) {
		ui.Column(c).Width(300).Height(400).Background(ui.RGB(255, 255, 255)).Children(func() {
			ui.Box(c).Height(60)
			msgs := r.ts.data.Messages
			ui.List(c, &r.ts.list, len(msgs), func(i int) {
				row := ui.Row(c).Height(60)
				row.Children(func() {
					if msgs[i].Role() == "user" {
						r.a.mpUserBubble(c, &msgs[i], ui.Box(c.Key("bubble")).Width(200).Height(40).Background(ui.RGB(255, 0, 0)))
					}
				})
			}).Width(300).Height(300)
		})
	}
	r.tt = ui.NewTester(view, 300, 400)
	return r
}

// top is the first mostly-red row at x=100, -1 when none.
func (r *sfoRig) top() int {
	img := r.tt.Image()
	for y := 0; y < 400; y++ {
		if px := img.RGBAAt(100, y); px.R > 200 && px.G < 128 {
			return y
		}
	}
	return -1
}

// run draws frames for d, 16ms apart.
func (r *sfoRig) run(d time.Duration) {
	for el := time.Duration(0); el < d; el += 16 * time.Millisecond {
		r.tt.Advance(16 * time.Millisecond)
		r.tt.Frame()
		r.tops = append(r.tops, r.top())
	}
}

// floats reports how many times the bubble came in: each run of frames
// off its place at rest (where the last frame has it) that follows the
// bubble settled there, or the start, is one. A bubble that never settles is a failure.
func (r *sfoRig) floats() int {
	rest := r.tops[len(r.tops)-1]
	if rest < 0 {
		r.t.Fatalf("the bubble is not drawn at the end; tops %v", r.tops)
	}
	// Settled is three frames in a row at rest: the float-in passes its
	// place on the way to its overshoot.
	n, still := 0, 3
	for _, y := range r.tops {
		if y == rest {
			still++
			continue
		}
		if still >= 3 {
			n++
		}
		still = 0
	}
	return n
}

func (r *sfoRig) wantFloats(n int, what string) {
	r.t.Helper()
	if got := r.floats(); got != n {
		r.t.Errorf("%s: floated in %d times, want %d; tops %v", what, got, n, r.tops)
	}
	if r.tt.FramePending() {
		r.t.Errorf("%s: the list still asks for frames at the end", what)
	}
}

func (r *sfoRig) sent() *api.Message {
	r.t.Helper()
	for i := range r.ts.data.Messages {
		if m := &r.ts.data.Messages[i]; m.Role() == "user" {
			return m
		}
	}
	r.t.Fatal("no user message in the list")
	return nil
}

// echo is the server's row for the placeholder: a new id, the same text,
// the placeholder's optimisticId when the server echoes it.
func (r *sfoRig) echo(withOID bool) api.Message {
	opt := *r.sent()
	if !ledger.IsOptimistic(opt.ID) {
		r.t.Fatalf("the sent row is %s, want the placeholder", opt.ID)
	}
	m := opt.Clone()
	m.ID, m.Message.ID = "srv-1", "srv-1"
	m.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	if !withOID {
		m.Metadata.OptimisticID = ""
	}
	return m
}

func TestSentMessageFloatsInOnce(t *testing.T) {
	for _, tc := range []struct {
		name    string
		withOID bool          // the server echoes optimisticId (both servers do)
		echoAt  time.Duration // when the echo lands after the send
	}{
		{"echo mid-float", true, 160 * time.Millisecond},
		{"echo after the float", true, 700 * time.Millisecond},
		{"echo before the first frame", true, 0},
		{"positional claim, no optimisticId", false, 160 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newSfoRig(t)
			r.a.sendTo("t", "hello")
			if tc.echoAt > 0 {
				r.run(tc.echoAt)
			}
			key := r.ts.rowKey(0)
			r.a.onMessage(r.echo(tc.withOID), true)
			if m := r.sent(); m.ID != "srv-1" {
				t.Fatalf("the echo did not take the placeholder's place: %s", m.ID)
			}
			if tc.withOID && r.ts.rowKey(0) != key {
				t.Errorf("the list's row key changed with the swap: %v → %v", key, r.ts.rowKey(0))
			}
			r.run(time.Second)
			// A refetch, a later message_updated, the thread drawn again:
			// none of them is a send.
			snap := &api.ThreadWithMessages{Thread: api.Thread{ID: "t"}, Messages: append([]api.Message(nil), r.ts.data.Messages...)}
			r.a.applySnapshot(r.ts, snap, nowMs())
			r.a.onMessage(*r.sent(), false)
			r.run(time.Second)
			r.wantFloats(1, tc.name)
		})
	}
}

// A user message from another device floats in once when it arrives live;
// one in a fetch (the thread opened, a reload) is simply there.
func TestArrivedMessageFloatsInOnce(t *testing.T) {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	r := newSfoRig(t)
	m := api.Message{ID: "srv-9", ThreadID: "t", CreatedAt: now, Message: api.UIMessage{ID: "srv-9", Role: "user", Parts: []api.Part{{Type: "text", Text: "from the phone"}}},
		Metadata: api.Meta{OptimisticID: "optimistic-99"}}
	r.a.onMessage(m, true)
	r.run(time.Second)
	r.a.applySnapshot(r.ts, &api.ThreadWithMessages{Thread: api.Thread{ID: "t"}, Messages: []api.Message{m}}, nowMs())
	r.run(time.Second)
	r.wantFloats(1, "arrived live")

	old := m
	old.ID, old.Message.ID = "srv-8", "srv-8"
	r = newSfoRig(t, old) // fetched, created just now
	r.run(time.Second)
	r.wantFloats(0, "fetched")
}

// Nothing but setMessages and the live arrival may earn an entry motion:
// mpEntryOf only ever latches a message still. A new caller that starts
// one from drawing (by an id, a timestamp) is the bug this guards.
func TestEntryMotionIsEarnedNotDrawn(t *testing.T) {
	b, err := os.ReadFile("mp_messages.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	i := strings.Index(src, "func (a *App) mpEntryOf(")
	j := strings.Index(src[i:], "\n}\n")
	body := src[i : i+j]
	for _, bad := range []string{"mpEntryFull", "mpEntrySheen", "msgSentAt", "m.ID"} {
		if strings.Contains(body, bad) {
			t.Errorf("mpEntryOf uses %s: the entry motion must be earned by a send or a live arrival (mpNoteWrite, mpNoteArrival), keyed by ledger.SendKey — never decided when a row is drawn (postmortem/364)", bad)
		}
	}
}
