package app

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestC4AgentCap(t *testing.T) {
	var l []string
	for _, k := range []string{"a", "b", "c", "d", "e"} {
		l = c4WithAgentWs(l, k)
	}
	if want := []string{"b", "c", "d", "e"}; !reflect.DeepEqual(l, want) {
		t.Fatalf("cap: %v, want %v", l, want)
	}
	l = c4WithAgentWs(l, "c") // a touch moves it to the end
	if want := []string{"b", "d", "e", "c"}; !reflect.DeepEqual(l, want) {
		t.Fatalf("touch: %v, want %v", l, want)
	}
}

func TestC4Snapshot(t *testing.T) {
	w := &bpWs{tabs: []*bpTab{
		{id: "1", url: "https://a.test", title: "A", pinned: true, origin: "user"},
		{id: "2"}, // blank: left out
		{id: "3", url: "https://b.test", title: "B", origin: "agent", envID: "env-x"},
	}, active: "3"}
	tabs, active := c4Snapshot(w)
	if len(tabs) != 2 || active != 1 || tabs[1] != (c4SessionTab{URL: "https://b.test", Title: "B", Origin: "agent", EnvID: "env-x"}) || !tabs[0].Pinned {
		t.Fatalf("snapshot %+v active %d", tabs, active)
	}
	w.active = "2"
	if _, active := c4Snapshot(w); active != -1 {
		t.Fatalf("blank active tab: %d", active)
	}
}

func TestC4HapticCompose(t *testing.T) {
	for _, c := range []struct{ style, strength, want string }{
		{"edc", "strong", "medium,25,strong"},
		{"single", "medium", "medium"},
		{"double", "strong", "strong,45,medium"},
		{"engage", "weak", "weak,30,weak"},
		{"triple", "medium", "weak,35,weak,35,medium"},
		{"soft", "strong", "alignment"},
		{"edc", "bogus", "medium,25,strong"},
	} {
		if got := c4ComposeHaptic(c.style, c.strength); got != c.want {
			t.Errorf("compose(%s, %s) = %q, want %q", c.style, c.strength, got, c.want)
		}
	}
	for _, c := range []struct {
		dt   float64
		end  bool
		want string
	}{{10, true, "strong,40,medium"}, {10, false, ""}, {30, false, "medium"}, {100, false, "strong"}, {500, false, "medium,25,strong"}} {
		if got := c4ComposeEdcCrossing("strong", c.dt, c.end); got != c.want {
			t.Errorf("edc(dt=%v end=%v) = %q, want %q", c.dt, c.end, got, c.want)
		}
	}
	for seq, ok := range map[string]bool{
		"generic": true, "weak,30,strong": true, "level,999": true, "": false, "loud": false,
		"weak,1000": false, strings.Repeat("weak,", 13) + "weak": false,
	} {
		if c4HapticValid(seq) != ok {
			t.Errorf("valid(%q) != %v", seq, ok)
		}
	}
	plan := c4HapticPlan("weak,30,medium,900,strong")
	want := []c4HapticStep{{0, "weak"}, {30 * time.Millisecond, "medium"}, {530 * time.Millisecond, "strong"}}
	if !reflect.DeepEqual(plan, want) {
		t.Fatalf("plan %+v, want %+v", plan, want)
	}
}

func TestC4Ratchet(t *testing.T) {
	r := &c4Ratchet{last: -1}
	t0 := time.Unix(0, 0)
	at := func(ms int) time.Time { return t0.Add(time.Duration(ms) * time.Millisecond) }
	steps := []struct {
		idx, ms int
		want    string
	}{
		{2, 0, "medium,25,strong"}, // first crossing: slow
		{2, 5, ""},                 // same marker: nothing
		{3, 15, ""},                // too fast: dropped
		{4, 45, "medium"},          // 30ms after the last crossing: a light tooth
		{5, 60, ""},                // 15ms
		{9, 300, "strong,40,medium"},
	}
	for _, s := range steps {
		if got := r.cross(s.idx, 10, at(s.ms), "edc", "strong"); got != s.want {
			t.Fatalf("cross(%d @%dms) = %q, want %q", s.idx, s.ms, got, s.want)
		}
	}
	r.cross(-1, 10, at(400), "", "")
	if got := r.cross(9, 10, at(401), "single", "weak"); got != "weak" {
		t.Fatalf("after close, the same marker plays again: %q", got)
	}
}
