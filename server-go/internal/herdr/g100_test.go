package herdr

import (
	"os"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// goldenCases reads testdata/<name>-cases.json and <name>-golden.jsonl.
func goldenCases(t *testing.T, name string) ([]*jsonx.Object, []string) {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + name + "-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonx.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	var cases []*jsonx.Object
	for _, c := range asList(ccGet(doc, "cases")) {
		cases = append(cases, objOf(c))
	}
	goldenRaw, err := os.ReadFile("testdata/" + name + "-golden.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	golden := strings.Split(strings.TrimSuffix(string(goldenRaw), "\n"), "\n")
	if len(golden) != len(cases) {
		t.Fatalf("golden has %d lines, cases %d", len(golden), len(cases))
	}
	return cases, golden
}

// TestAlertTextGolden: AlertText words a notification as alertText does
// (electron/herdr/alerttext.golden.test.ts).
func TestAlertTextGolden(t *testing.T) {
	cases, golden := goldenCases(t, "alerttext")
	for i, c := range cases {
		ch := objOf(c.Val("change"))
		turn, _ := c.Val("turnTitle").(string)
		title, body := AlertText(AlertFacts{PaneID: strVal(ch, "pane_id"), TabID: strVal(ch, "tab_id"), WorkspaceID: strVal(ch, "workspace_id"), Agent: strVal(ch, "agent"), Title: strVal(ch, "title")},
			c.Val("snap"), strVal(c, "what"), turn)
		got := jsonx.MarshalString(obj("name", c.Val("name"), "out", obj("title", title, "body", body)))
		if got != golden[i] {
			t.Errorf("case %d:\n go: %s\n ts: %s", i, got, golden[i])
		}
	}
}

// TestSnapshotDeltaGolden: DiffSnapshot, ApplySnapshotDelta and
// SnapshotSender answer as snapshotDelta.ts does
// (electron/herdr/snapdelta.golden.test.ts).
func TestSnapshotDeltaGolden(t *testing.T) {
	cases, golden := goldenCases(t, "snapdelta")
	for i, c := range cases {
		var out any
		switch {
		case c.Has("diff"):
			pair := asList(c.Val("diff"))
			prev, next := objOf(pair[0]), objOf(pair[1])
			delta := DiffSnapshot(prev, next)
			var applied any
			var d any
			if delta != nil {
				d = delta
				if a := ApplySnapshotDelta(prev, delta); a != nil {
					applied = a
				}
			}
			out = obj("delta", d, "applied", applied)
		case c.Has("apply"):
			pair := asList(c.Val("apply"))
			if a := ApplySnapshotDelta(objOf(pair[0]), objOf(pair[1])); a != nil {
				out = a
			}
		default:
			skip := map[int]bool{}
			for _, v := range asList(c.Val("skip")) {
				skip[int(v.(float64))] = true
			}
			sent := []any{}
			at := 0
			send := SnapshotSender(func(m *jsonx.Object) bool {
				ok := !skip[at]
				sent = append(sent, obj("m", m, "ok", ok))
				return ok
			})
			msgs := asList(c.Val("sender"))
			for ; at < len(msgs); at++ {
				send(objOf(msgs[at]))
			}
			out = sent
		}
		got := jsonx.MarshalString(obj("name", c.Val("name"), "out", out))
		if got != golden[i] {
			t.Errorf("case %d %v:\n go: %s\n ts: %s", i, c.Val("name"), got, golden[i])
		}
	}
}

// TestG100MirrorsNode: the parts of alert-text.ts and snapshotDelta.ts
// this port follows.
func TestG100MirrorsNode(t *testing.T) {
	for file, wants := range map[string][]string{
		"alert-text.ts": {
			"const tabName = tab ? tab.label || `Tab ${tab.number ?? ''}`.trim() : '';",
			"if (turnTitle) return { title: turnTitle, body: [what, tabName, workspace].filter(Boolean).join(' · ') };",
			"const title = [tabName || workspace || agent, task].filter(Boolean).join(' · ');",
			"const body = [what, tabName ? workspace : ''].filter(Boolean).join(' · ');",
			"if ((agent === 'pi' || agent === 'omp') && (t === 'π' || t.startsWith('π - '))) return '';",
			"if (agent === 'codex' && t.toLowerCase() === 'codex') return '';",
		},
		"snapshotDelta.ts": {
			"    workspaces: 'workspace_id',\n    tabs: 'tab_id',\n    panes: 'pane_id',\n    layouts: 'tab_id',\n    agents: 'pane_id',\n};",
			"const upsert = value.filter((item, i) => old.get(nextIds[i]) !== JSON.stringify(item)) as Obj[];",
			"if (order.length !== byId.size || new Set(order).size !== order.length) return null;",
			"if (message.type === 'herdr') sent = null;",
			"const out = delta ? { type: 'snapshot_delta', seq, ...delta } : { type: 'snapshot', snapshot: next, seq };",
			"sent = sendJson(out) ? next : null;",
		},
	} {
		src := readNodeSource(t, file)
		for _, want := range wants {
			if !strings.Contains(src, want) {
				t.Errorf("%s no longer has %q", file, want)
			}
		}
	}
}
