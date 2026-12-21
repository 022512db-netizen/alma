package herdr

import (
	"bytes"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestSnapshotEncodingMatchesMarshal: a kept encoding is Marshal's bytes,
// and a diff of two kept encodings is the diff of the snapshots (the
// snapdelta golden cases, every pair both ways and with itself).
func TestSnapshotEncodingMatchesMarshal(t *testing.T) {
	cases, _ := goldenCases(t, "snapdelta")
	var snaps []*jsonx.Object
	for _, c := range cases {
		if c.Has("diff") {
			for _, v := range asList(c.Val("diff")) {
				if o := objOf(v); o != nil {
					snaps = append(snaps, o)
				}
			}
		}
	}
	if len(snaps) < 4 {
		t.Fatalf("only %d snapshots", len(snaps))
	}
	encs := map[*jsonx.Object]*snapEnc{}
	for i, s := range snaps {
		e := encodeSnapshot(s, nil, 0)
		if got, want := string(e.b), jsonx.MarshalString(s); got != want {
			t.Fatalf("snapshot %d:\n enc: %s\n marshal: %s", i, got, want)
		}
		msg, _ := e.message()
		if got, want := string(msg), jsonx.MarshalString(snapshotMessage(s)); got != want {
			t.Fatalf("snapshot %d message:\n enc: %s\n marshal: %s", i, got, want)
		}
		encs[s] = e
	}
	for i, a := range snaps {
		for j, b := range snaps {
			got := jsonx.MarshalString(diffEncoded(encs[a], encs[b]))
			want := jsonx.MarshalString(diffMarshalled(a, b))
			if got != want {
				t.Errorf("diff %d→%d:\n enc: %s\n marshal: %s", i, j, got, want)
			}
		}
	}
}

// TestSnapshotMessageJSONOnlyForSnapshotMessages: a snapshot message with
// another field, or another order, is marshalled as it is.
func TestSnapshotMessageJSONOnlyForSnapshotMessages(t *testing.T) {
	snap := obj("panes", []any{obj("pane_id", "p1")})
	keepSnapEnc(encodeSnapshot(snap, nil, 0))
	if raw, _, ok := snapshotMessageJSON(snapshotMessage(snap)); !ok || string(raw) != jsonx.MarshalString(snapshotMessage(snap)) {
		t.Fatalf("snapshotMessage: %q %v", raw, ok)
	}
	for _, m := range []*jsonx.Object{
		obj("type", "snapshot", "snapshot", snap, "seq", float64(1)),
		obj("snapshot", snap, "type", "snapshot"),
		obj("type", "snapshot", "snapshot", obj("panes", []any{})),
	} {
		if _, _, ok := snapshotMessageJSON(m); ok {
			t.Errorf("%s: used the kept encoding", jsonx.MarshalString(m))
		}
	}
}

// TestSnapshotMessageOfUnchangedRead: a read whose snapshot encodes as the
// last one did sends that one's message bytes, which are still Marshal's,
// and the next changed read does not write into them.
func TestSnapshotMessageOfUnchangedRead(t *testing.T) {
	h := &HubState{}
	raw := func(title string) *jsonx.Object {
		return obj("panes", []any{obj("pane_id", "p1", "terminal_title", title)}, "tabs", []any{})
	}
	s1, changed, _ := h.Apply(raw("a"), 0)
	if !changed {
		t.Fatal("first read not changed")
	}
	m1, sum1 := snapEncOf(s1).message()
	keep := string(m1)
	s2, changed, _ := h.Apply(raw("a"), 0)
	if changed {
		t.Fatal("same read changed")
	}
	m2, sum2 := snapEncOf(s2).message()
	if string(m2) != jsonx.MarshalString(snapshotMessage(s2)) || sum2 != sum1 {
		t.Fatalf("unchanged read message %q", m2)
	}
	s3, changed, _ := h.Apply(raw("bb"), 0)
	if !changed {
		t.Fatal("changed read not changed")
	}
	if m3, _ := snapEncOf(s3).message(); string(m3) != jsonx.MarshalString(snapshotMessage(s3)) {
		t.Fatalf("changed read message %q", m3)
	}
	if string(m1) != keep || string(m2) != keep {
		t.Fatalf("a sent message was written over: %q %q", m1, m2)
	}
}

// TestSameJSONAt: as comparing JSON.stringify of both, undefined apart.
func TestSameJSONAt(t *testing.T) {
	shared := obj("agent", "claude", "value", "s1")
	vals := []any{nil, "s1", "s2", float64(1), shared, obj("agent", "claude", "value", "s1"),
		obj("value", "s1", "agent", "claude"), []any{"a"}, []any{"a"}, true}
	var bufs [2]bytes.Buffer
	for i, a := range append(vals, "absent") {
		for j, b := range append(vals, "absent") {
			oa, ob := jsonx.NewObject(), jsonx.NewObject()
			if i < len(vals) {
				oa.Set("k", a)
			}
			if j < len(vals) {
				ob.Set("k", b)
			}
			want := (i < len(vals)) == (j < len(vals)) &&
				(i == len(vals) || jsonx.MarshalString(a) == jsonx.MarshalString(b))
			if got := sameJSONAt(oa, ob, "k", &bufs); got != want {
				t.Errorf("%v vs %v: %v, want %v", a, b, got, want)
			}
		}
	}
}
