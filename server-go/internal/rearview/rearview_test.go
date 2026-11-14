package rearview

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func setup(t *testing.T) (*router.Registry, *State, *int, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "rearview")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	st := &State{Enabled: true, Dir: dir}
	calls := 0
	reg := router.New("")
	(&Service{Sync: func(context.Context) (State, error) { calls++; return *st, nil }}).Register(reg)
	return reg, st, &calls, dir
}

func get(t *testing.T, reg *router.Registry, target string, code int) string {
	t.Helper()
	return string(jsonx.Marshal(routetest.Want(t, reg, "GET", target, "", code)))
}

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReads(t *testing.T) {
	reg, st, calls, dir := setup(t)
	if got := get(t, reg, "/api/rearview/entries", 200); got != `{"entries":[]}` {
		t.Fatal(got)
	}
	if got := get(t, reg, "/api/rearview/stats", 200); got != `{"total":0,"byMark":{"✓":0,"!":0,"?":0},"byWaypoint":{},"avgChainLength":0}` {
		t.Fatal(got)
	}
	if got := get(t, reg, "/api/rearview/status", 200); got != `{"count":0,"lastMilestone":0,"nextMilestone":100,"pendingMilestoneAck":false}` {
		t.Fatal(got)
	}
	write(t, filepath.Join(dir, "ledger.jsonl"), strings.Join([]string{
		`{"i":"rv_1","t":"2026-01-01T00:00Z","c":"turn>bash!>provider","m":"✓","x":{"threadId":"t1"}}`,
		`not json`, ``, `null`, `5`, `{"c":5}`, `["c"]`,
		`{"i":"rv_2","t":"2026-01-01T00:01Z","c":"agent>task?","m":"!"}` + "\r",
		`{"i":"rv_1","c":"turn>0>12","m":"?","z":1}`,
	}, "\n")+"\n")
	all := `{"entries":[{"i":"rv_1","c":"turn>0>12","m":"?","z":1},{"i":"rv_2","t":"2026-01-01T00:01Z","c":"agent>task?","m":"!"},` +
		`{"i":"rv_1","t":"2026-01-01T00:00Z","c":"turn>bash!>provider","m":"✓","x":{"threadId":"t1"}}]}`
	for _, q := range []string{"", "?limit=", "?limit=0", "?limit=abc", "?limit=Infinity", "?limit=1e400", "?other=1"} {
		if got := get(t, reg, "/api/rearview/entries"+q, 200); got != all {
			t.Fatalf("%q: %s", q, got)
		}
	}
	// slice(-limit) over the raw non-empty lines, then the filter.
	if got := get(t, reg, "/api/rearview/entries?limit=%202.7%20", 200); got != `{"entries":[{"i":"rv_1","c":"turn>0>12","m":"?","z":1},{"i":"rv_2","t":"2026-01-01T00:01Z","c":"agent>task?","m":"!"}]}` {
		t.Fatal(got)
	}
	// slice(7): a negative limit counts from the front.
	if got := get(t, reg, "/api/rearview/entries?limit=-7", 200); got != `{"entries":[{"i":"rv_1","c":"turn>0>12","m":"?","z":1}]}` {
		t.Fatal(got)
	}
	// The newest line with the id wins.
	if got := get(t, reg, "/api/rearview/entry/rv_1", 200); got != `{"i":"rv_1","c":"turn>0>12","m":"?","z":1}` {
		t.Fatal(got)
	}
	if got := get(t, reg, "/api/rearview/entry/rv_9", 404); got != `{"error":"entry not found"}` {
		t.Fatal(got)
	}
	// Array-index waypoint names come first, as in a JS object; 8/3 rounds.
	if got := get(t, reg, "/api/rearview/stats", 200); got != `{"total":3,"byMark":{"✓":1,"!":1,"?":1},"byWaypoint":{"0":1,"12":1,"turn":2,"agent":1,"task":1,"bash":1,"provider":1},"avgChainLength":2.67}` {
		t.Fatal(got)
	}

	// status: count and milestone from Node; the ack from meta.json.
	st.Count, st.LastMilestone = 120, 100
	for meta, pending := range map[string]bool{
		``: true, `{`: true, `null`: true, `5`: true, `{"ackedMilestone":100}`: false,
		`{"ackedMilestone":"100"}`: false, `{"ackedMilestone":"x"}`: true, `{"ackedMilestone":true}`: true, `{"ackedMilestone":500}`: false,
	} {
		_ = os.Remove(filepath.Join(dir, "meta.json"))
		if meta != "" {
			write(t, filepath.Join(dir, "meta.json"), meta)
		}
		want := `{"count":120,"lastMilestone":100,"nextMilestone":500,"pendingMilestoneAck":` + map[bool]string{true: "true", false: "false"}[pending] + `}`
		if got := get(t, reg, "/api/rearview/status", 200); got != want {
			t.Fatalf("meta %q: %s", meta, got)
		}
	}
	st.Count = 60000
	if got := get(t, reg, "/api/rearview/status", 200); !strings.Contains(got, `"nextMilestone":null`) {
		t.Fatal(got)
	}
	if *calls == 0 {
		t.Fatal("no bridge calls")
	}
}

func TestToFixed2(t *testing.T) {
	for x, want := range map[float64]float64{0.125: 0.13, 1.005: 1, 2.675: 2.67, 8.0 / 3: 2.67, 1.5: 1.5, 2: 2, 0.375: 0.38} {
		if got := toFixed2(x); got != want {
			t.Errorf("toFixed2(%v) = %v, want %v", x, got, want)
		}
	}
}

func TestDefers(t *testing.T) {
	reg, st, _, dir := setup(t)
	isDefer := func(target string) {
		t.Helper()
		if _, err := routetest.Do(t, reg, "GET", target, ""); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%s: %v, want defer", target, err)
		}
	}
	for _, q := range []string{"?limit=1&limit=2", "?limit[]=1", "?limit=%zz", "?a;b"} {
		isDefer("/api/rearview/entries" + q)
	}
	ledger := filepath.Join(dir, "ledger.jsonl")
	for _, l := range []string{`{"c":"turn","m":5}`, `{"c":"turn"}`, `{"c":"toString","m":"✓"}`, `{"c":"turn","m":"constructor"}`} {
		write(t, ledger, l+"\n")
		isDefer("/api/rearview/stats")
	}
	for _, l := range []string{"{\"c\":\"\xff\"}", `{"c":"\udc00"}`} {
		write(t, ledger, l+"\n")
		isDefer("/api/rearview/entries")
		isDefer("/api/rearview/stats")
		isDefer("/api/rearview/entry/x")
	}
	write(t, filepath.Join(dir, "meta.json"), `{"ackedMilestone":[1]}`)
	isDefer("/api/rearview/status")
	_ = os.Remove(filepath.Join(dir, "meta.json"))
	st.Enabled = false
	isDefer("/api/rearview/status")
	isDefer("/api/rearview/entries")
	reg2 := router.New("")
	(&Service{Sync: func(context.Context) (State, error) { return State{}, errors.New("down") }}).Register(reg2)
	if _, err := routetest.Do(t, reg2, "GET", "/api/rearview/status", ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatal(err)
	}
}
