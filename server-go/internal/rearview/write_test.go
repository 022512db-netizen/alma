package rearview

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestAck(t *testing.T) {
	reg, st, _, dir := setup(t)
	st.Count, st.LastMilestone = 120, 100
	if got := jsonx.MarshalString(routetest.Want(t, reg, "POST", "/api/rearview/ack", "", 200)); got != `{"ok":true}` {
		t.Fatal(got)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "meta.json"))
	if string(b) != `{"count":120,"lastMilestone":100,"ackedMilestone":100}` {
		t.Fatal(string(b))
	}
	// Other keys are kept, in place.
	write(t, filepath.Join(dir, "meta.json"), `{"x":1,"ackedMilestone":5,"count":3}`)
	routetest.Want(t, reg, "POST", "/api/rearview/ack", "", 200)
	b, _ = os.ReadFile(filepath.Join(dir, "meta.json"))
	if string(b) != `{"x":1,"ackedMilestone":100,"count":120,"lastMilestone":100}` {
		t.Fatal(string(b))
	}
	if got := get(t, reg, "/api/rearview/status", 200); got != `{"count":120,"lastMilestone":100,"nextMilestone":500,"pendingMilestoneAck":false}` {
		t.Fatal(got)
	}
	for _, bad := range []string{`[]`, `null`, `nope`} {
		write(t, filepath.Join(dir, "meta.json"), bad)
		if _, err := routetest.Do(t, reg, "POST", "/api/rearview/ack", ""); !errors.Is(err, httpx.ErrDefer) {
			t.Fatal(bad, err)
		}
	}
	st.Enabled = false
	if _, err := routetest.Do(t, reg, "POST", "/api/rearview/ack", ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatal(err)
	}
}

func TestFreeze(t *testing.T) {
	reg, st, _, dir := setup(t)
	st.LastMilestone = 100
	now = func() time.Time { return time.UnixMilli(1767225600000) } // 2026-01-01T00:00:00Z
	defer func() { now = time.Now }()
	write(t, filepath.Join(dir, "ledger.jsonl"), `{"i":"rv_1","t":"T1","c":"turn>bash","m":"✓","x":{"threadId":"secret"}}
{"i":"rv_2","t":"T2","c":"agent","m":"!"}
{"c":"x","m":5,"t":null}
`)
	o := routetest.Obj(t, reg, "POST", "/api/rearview/freeze", "", 200)
	p, _ := o.Val("path").(string)
	if p != filepath.Join(dir, "snapshots", "rearview-2026-01-01-mjuohs00.txt") || o.Val("lines") != 3.0 {
		t.Fatal(jsonx.MarshalString(o))
	}
	b, _ := os.ReadFile(p)
	want := "# Alma 倒后镜快照 / Rearview snapshot\n# 3 lines. Columns: time(minute) id chain mark.\n" +
		"# Contains ONLY predefined system waypoints — no prompts, names, arguments, outputs or identity.\n" +
		"T1 rv_1 turn>bash ✓\nT2 rv_2 agent !\nnull undefined x 5\n"
	if string(b) != want {
		t.Fatalf("%q", b)
	}
	meta, _ := os.ReadFile(filepath.Join(dir, "meta.json"))
	if string(meta) != `{"count":0,"lastMilestone":100,"ackedMilestone":100}` {
		t.Fatal(string(meta))
	}

	now = func() time.Time { return time.UnixMilli(1767225600001) }
	o = routetest.Obj(t, reg, "POST", "/api/rearview/freeze", `{"onlyMarks":["!","bogus",1]}`, 200)
	b, _ = os.ReadFile(o.Val("path").(string))
	if o.Val("lines") != 1.0 || string(b[len(b)-len("T2 rv_2 agent !\n"):]) != "T2 rv_2 agent !\n" {
		t.Fatalf("%q", b)
	}
	// Only invalid marks: no filter.
	if o := routetest.Obj(t, reg, "POST", "/api/rearview/freeze", `{"onlyMarks":["bogus"]}`, 200); o.Val("lines") != 3.0 {
		t.Fatal(jsonx.MarshalString(o))
	}
	if _, err := routetest.Do(t, reg, "POST", "/api/rearview/freeze", `[1]`); !errors.Is(err, httpx.ErrDefer) {
		t.Fatal(err)
	}
	// Empty ledger: one blank line.
	write(t, filepath.Join(dir, "ledger.jsonl"), "")
	now = func() time.Time { return time.UnixMilli(1767225600002) }
	o = routetest.Obj(t, reg, "POST", "/api/rearview/freeze", "", 200)
	b, _ = os.ReadFile(o.Val("path").(string))
	if o.Val("lines") != 0.0 || b[len(b)-2] != '\n' || b[len(b)-1] != '\n' {
		t.Fatalf("%q", b)
	}
}
