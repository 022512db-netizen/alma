package herdr

import (
	"os"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestPhoneAlertGolden: phone-alert-gate.ts PhoneAlertGate (with the hub
// listener's seen call) and its Go port let the same changes through to
// the phone, for every case in testdata/phonealert-cases.json
// (phonealert.golden.test.ts writes the golden).
func TestPhoneAlertGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/phonealert-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonx.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	cases := asList(ccGet(doc, "cases"))
	goldenRaw, err := os.ReadFile("testdata/phonealert-golden.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	golden := strings.Split(strings.TrimSuffix(string(goldenRaw), "\n"), "\n")
	if len(golden) != len(cases) {
		t.Fatalf("golden has %d lines, cases %d", len(golden), len(cases))
	}
	for i, cv := range cases {
		c := objOf(cv)
		g := &PhoneAlertGate{}
		out := []any{}
		for _, opv := range asList(c.Val("ops")) {
			op := objOf(opv)
			now := jsonx.ToNumber(op.Val("now"))
			var r any
			switch {
			case op.Has("seen"):
				ids := []string{}
				for _, id := range asAnyList(op.Val("seen")) {
					ids = append(ids, jsonx.ToString(id))
				}
				g.Seen(ids, now)
			case op.Has("snap"):
				g.SeenSnapshot(op.Val("snap"), now)
			case op.Has("allow"):
				r = g.Allow(objOf(op.Val("allow")), now)
			default:
				t.Fatalf("unknown op %s", jsonx.MarshalString(opv))
			}
			out = append(out, []any{r, puEntries(g.born), puEntries(g.worked), puEntries(g.finished), g.started})
		}
		got := jsonx.MarshalString(obj("name", c.Val("name"), "out", out))
		if got != golden[i] {
			t.Errorf("case %d %v:\n go: %s\n ts: %s", i, c.Val("name"), got, golden[i])
		}
	}
}

// TestPhoneAlertMirrorsNode: the lines of phone-alert-gate.ts and index.ts
// this port follows are still there (a change to them is a change to port).
func TestPhoneAlertMirrorsNode(t *testing.T) {
	gate := readNodeSource(t, "phone-alert-gate.ts")
	for _, want := range []string{
		"export const PHONE_ALERT_STARTUP_MS = 20_000;",
		"export const PHONE_ALERT_BLOCKED_AFTER_WORK_MS = 120_000;",
		"export const PHONE_ALERT_DONE_COOLDOWN_MS = 60_000;",
		"for (const id of paneIds) if (!this.born.has(id)) this.born.set(id, this.started ? now : 0);",
		"for (const map of [this.born, this.worked, this.finished]) for (const id of map.keys()) if (!live.has(id)) map.delete(id);",
		"if (change.to !== 'blocked' && !(change.to === 'done' && change.from === 'working')) return false;",
		"if (now - (this.born.get(id) ?? 0) < PHONE_ALERT_STARTUP_MS) return false;",
		"return change.from === 'working' || (worked !== undefined && now - worked <= PHONE_ALERT_BLOCKED_AFTER_WORK_MS);",
		"if (last !== undefined && now - last < PHONE_ALERT_DONE_COOLDOWN_MS) return false;",
	} {
		if !strings.Contains(gate, want) {
			t.Errorf("phone-alert-gate.ts no longer has %q", want)
		}
	}
	index := readNodeSource(t, "index.ts")
	for _, want := range []string{
		"((message.snapshot as { panes?: { pane_id: string }[] } | null)?.panes ?? []).map(p => p.pane_id),",
		"const pushable = this.phoneAlerts.allow(change, Date.now()); // phone-alert-gate.ts",
	} {
		if !strings.Contains(index, want) {
			t.Errorf("index.ts no longer has %q", want)
		}
	}
}
