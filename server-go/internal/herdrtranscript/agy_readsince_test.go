package herdrtranscript

import (
	"os"
	"path/filepath"
	"testing"
)

// TestAgyReadSinceReturnsNilWithActiveCeiling: when an agy index-only /rewind
// sets a ceiling on the transcript file, ReadSince(size) must return nil so
// /api/herdr/chat falls back to ReadBefore and sends the rewound full page
// instead of an empty delta past the abandoned steps.
func TestAgyReadSinceReturnsNilWithActiveCeiling(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "transcript.jsonl")
	data := "" +
		`{"step_index":0,"type":"user","content":"one"}` + "\n" +
		`{"step_index":1,"type":"assistant","content":"two"}` + "\n" +
		`{"step_index":2,"type":"user","content":"three"}` + "\n"
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	tr := &Transcript{Path: path, Format: Agy}

	// Before rewind: ReadSince at EOF returns an empty delta.
	page, err := tr.ReadSince(st.Size(), 2000, 32<<20)
	if err != nil {
		t.Fatal(err)
	}
	if page == nil || len(page.Items) != 0 || page.Start != st.Size() {
		t.Fatalf("before ceiling: got %+v", page)
	}

	// Index-only rewind sets a ceiling at step 1 (mtime + 10s).
	moved, err := tr.AgyIndexed(&AgyIndex{Count: 1, At: float64(st.ModTime().UnixMilli() + 10_000)}, nil)
	if err != nil || !moved {
		t.Fatalf("AgyIndexed: moved=%v err=%v", moved, err)
	}
	defer func() {
		agyParseMu.Lock()
		delete(agyCeilings, path)
		agyParseMu.Unlock()
	}()

	page, err = tr.ReadSince(st.Size(), 2000, 32<<20)
	if err != nil {
		t.Fatal(err)
	}
	if page != nil {
		t.Fatalf("with active ceiling: expected nil from ReadSince, got %+v", page)
	}
}
