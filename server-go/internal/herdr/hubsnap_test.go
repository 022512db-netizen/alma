package herdr

import (
	"os"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestHubSnapGolden runs every case in testdata/hubsnap-cases.json and
// compares each line to testdata/hubsnap-golden.jsonl, which
// electron/herdr/hubsnap.golden.test.ts writes from the TypeScript code
// (HERDR_GOLDEN_UPDATE=1).
func TestHubSnapGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/hubsnap-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonx.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	cases, _ := doc.([]any)
	goldenRaw, err := os.ReadFile("testdata/hubsnap-golden.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	golden := strings.Split(strings.TrimSuffix(string(goldenRaw), "\n"), "\n")
	if len(golden) != len(cases) {
		t.Fatalf("golden has %d lines, cases %d", len(golden), len(cases))
	}
	for i, c := range cases {
		o, _ := jsonx.AsObject(c)
		name, _ := o.Val("name").(string)
		line := jsonx.NewObject()
		line.Set("name", name)
		line.Set("out", runHubSnapCase(t, o))
		if got := jsonx.MarshalString(line); got != golden[i] {
			t.Errorf("%s:\n got %s\nwant %s", name, got, golden[i])
		}
	}
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func runHubSnapCase(t *testing.T, c *jsonx.Object) any {
	str := func(k string) string { s, _ := c.Val(k).(string); return s }
	switch str("op") {
	case "coreAgentOf":
		return nullStr(CoreAgentOf(objOf(c.Val("terminal"))))
	case "coreStatusOf":
		return CoreStatusOf(objOf(c.Val("terminal")), str("agent"), c.Val("seen") == true)
	case "spinnerless":
		return Spinnerless(str("title"))
	case "seenTerminals":
		// A Set keeps insertion order: the attention entries' order.
		seen := SeenTerminals(c.Val("view"))
		out := []any{}
		if att := objOf(val(objOf(c.Val("view")), "attention")); att != nil {
			for _, k := range att.Keys() {
				if seen[k] {
					out = append(out, k)
				}
			}
		}
		return out
	case "coreSnapshot":
		sessions := objOf(c.Val("sessions"))
		seen := map[string]bool{}
		for _, s := range strsOf(c.Val("seen")) {
			seen[s] = true
		}
		layout := c.Val("layout")
		snap := CoreSnapshot(asList(c.Val("terminals")), layout, func(term *jsonx.Object, _ string) any {
			a, _ := term.Val("address").(string)
			return val(sessions, a)
		}, str("home"), seen, nil)
		o := jsonx.NewRecord(4)
		o.Set("workspaces", snap.Workspaces)
		o.Set("tabs", snap.Tabs)
		o.Set("panes", snap.Panes)
		o.Set("layouts", snap.Layouts)
		return o
	case "mergeSnapshots":
		return MergeSnapshots(objOf(c.Val("old")), objOf(c.Val("core")))
	case "rollUp":
		raw := objOf(c.Val("raw"))
		set := objOf(c.Val("set"))
		var panes []any
		for _, v := range asList(raw.Val("panes")) {
			p := objOf(v)
			if more := objOf(val(set, jsonx.ToString(p.Val("pane_id")))); more != nil {
				q := p.Clone()
				for _, k := range more.Keys() {
					q.Set(k, more.Val(k))
				}
				v = q
			}
			panes = append(panes, v)
		}
		if panes == nil {
			panes = []any{}
		}
		return RollUp(raw, panes)
	case "hub":
		return hubSequence(asList(c.Val("steps")))
	}
	t.Fatalf("unknown op %s", str("op"))
	return nil
}

func asList(v any) []any { l, _ := v.([]any); return l }

func hubSequence(steps []any) []any {
	h := &HubState{}
	sent := []any{}
	var setup *jsonx.Object
	herdr := func() { sent = append(sent, h.HerdrMessage(setup)) }
	for _, v := range steps {
		s := objOf(v)
		if s.Has("setup") {
			setup = objOf(s.Val("setup"))
		}
		if s.Val("announce") == true {
			herdr()
		}
		if on, ok := s.Val("online").(bool); ok {
			var reason *string
			if r, ok := s.Val("reason").(string); ok {
				reason = &r
			}
			if h.SetOnline(on, reason) {
				herdr()
			}
		}
		if raw := objOf(s.Val("raw")); raw != nil {
			now, _ := s.Val("now").(float64)
			extras := objOf(s.Val("extras"))
			ws := objOf(s.Val("ws"))
			h.PaneExtras = func(id string, _ *jsonx.Object) *jsonx.Object { return objOf(val(extras, id)) }
			h.WorkspaceExtras = func(id string, _ []any) *jsonx.Object { return objOf(val(ws, id)) }
			snap, changed, changes := h.Apply(jsonx.DeepClone(raw).(*jsonx.Object), now)
			if changed {
				m := jsonx.NewRecord(2)
				m.Set("type", "snapshot")
				m.Set("snapshot", snap)
				sent = append(sent, m)
			}
			for _, ch := range changes {
				m := jsonx.NewRecord(2)
				m.Set("type", "status")
				m.Set("change", ch)
				sent = append(sent, m)
			}
		}
	}
	return sent
}
