package herdr

import (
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
