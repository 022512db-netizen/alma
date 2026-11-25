package cron

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G22: Node's first op start after SelfStart, same dir and zone, keeps the
// running scheduler (its interval phases are not re-armed); any other op
// start is Start's reset.
func TestNodeStartAdoptsSelfStart(t *testing.T) {
	h := newHarness(t)
	job := h.mustAdd(`{"name":"g22 adopt","scheduleType":"every","schedule":"5m","executionMode":"main","payload":{"threadId":"current-thread"}}`)
	k := mapKey(job.Val("id"))
	phase := func() float64 {
		var p float64
		h.do(func(*task) { p = h.s.live[k].nextTickAt })
		return p
	}
	before := phase()
	if before != float64(t0+300_000) {
		t.Fatalf("phase %v", before)
	}
	h.do(func(*task) { h.s.self = true }) // as SelfStart leaves it
	h.advance(1000)
	b := jsonx.NewObject()
	b.Set("op", "start")
	b.Set("dir", h.dir)
	b.Set("timezone", "UTC")
	h.s.nodeOp("start", b)
	if p := phase(); p != before {
		t.Fatalf("Node's op start re-armed the interval: %v, was %v", p, before)
	}
	if h.s.adopts(h.dir, "UTC") {
		t.Fatal("a second op start adopts too")
	}
}

func TestAdoptsOnlySameDirAndZone(t *testing.T) {
	h := newHarness(t)
	for _, c := range []struct {
		self      bool
		dir, zone string
		want      bool
	}{
		{true, h.dir, "UTC", true},
		{false, h.dir, "UTC", false},
		{true, h.dir, "Asia/Shanghai", false},
		{true, h.dir + "x", "UTC", false},
	} {
		h.do(func(*task) { h.s.self = c.self })
		if got := h.s.adopts(c.dir, c.zone); got != c.want {
			t.Errorf("%+v: adopts %v", c, got)
		}
	}
}

// G22: a self-started scheduler leaves /ws/threads alone (the dial would
// wake an idle Node) until Node's op start adopts it, or a run needs the
// socket: wsOpen lets it connect and waits for it.
func TestSelfStartHoldsSocket(t *testing.T) {
	for _, via := range []string{"node start", "a run"} {
		t.Run(via, func(t *testing.T) {
			var dials atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				dials.Add(1)
				c, err := websocket.Accept(w, r, nil)
				if err != nil {
					return
				}
				defer c.CloseNow()
				for {
					if _, _, err := c.Read(r.Context()); err != nil {
						return
					}
				}
			}))
			defer srv.Close()
			dir := t.TempDir()
			s := &Service{Now: time.Now, WSURL: func() string { return "ws" + strings.TrimPrefix(srv.URL, "http") }}
			defer s.Stop()
			s.SelfStart(dir, "UTC")
			time.Sleep(300 * time.Millisecond)
			if n := dials.Load(); n != 0 || s.wsOpenNow() {
				t.Fatalf("held socket dialled %d times", n)
			}
			if via == "node start" {
				s.nodeStart(dir, "UTC")
				for end := time.Now().Add(5 * time.Second); !s.wsOpenNow() && time.Now().Before(end); {
					time.Sleep(20 * time.Millisecond)
				}
			} else {
				ok := false
				s.run(func(tk *task) { ok = s.wsConnect(tk) })
				if !ok {
					t.Fatal("wsConnect: the released socket did not connect")
				}
			}
			if dials.Load() != 1 || !s.wsOpenNow() || s.wsHold() != nil {
				t.Fatalf("dials %d, open %v", dials.Load(), s.wsOpenNow())
			}
		})
	}
}
