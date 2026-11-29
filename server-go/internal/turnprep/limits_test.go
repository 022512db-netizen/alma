package turnprep

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func limitsFile(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	if body != "" {
		if err := os.WriteFile(filepath.Join(dir, "context-limits.json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func readLimits(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "context-limits.json"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// contextLimits.ts recordRejection's guards: no key, not finite, <= 1000,
// and a rejection at or below the new one already.
func TestApplyRejectionGuards(t *testing.T) {
	store := jsonx.NewObject()
	for _, n := range []float64{1000, 999, math.NaN(), math.Inf(1), -5} {
		if ApplyRejection(store, "p:m", n, 1) {
			t.Errorf("%v recorded", n)
		}
	}
	if ApplyRejection(store, "", 5000, 1) {
		t.Error("empty key recorded")
	}
	if !ApplyRejection(store, "p:m", 5000, 1) || ApplyRejection(store, "p:m", 5000, 2) || ApplyRejection(store, "p:m", 6000, 3) {
		t.Fatal("keeps the smallest")
	}
	if !ApplyRejection(store, "p:m", 4000, 4) {
		t.Fatal("a smaller one replaces it")
	}
	if got := string(jsonx.Marshal(store)); got != `{"p:m":{"rejectedAt":4000,"updatedAt":4}}` {
		t.Fatal(got)
	}
}

// The file as Node's persist writes it: acceptedAt kept, the key keeps its
// place, entries without a numeric rejectedAt dropped (initContextLimits).
func TestRecordRejectionFile(t *testing.T) {
	dir := limitsFile(t, `{"a:x":{"rejectedAt":9000,"acceptedAt":7000,"updatedAt":1},"bad":{"rejectedAt":"no"},"b:y":{"rejectedAt":3000,"updatedAt":2}}`)
	changed, err := RecordRejection(dir, "a:x", 8000, 42)
	if err != nil || !changed {
		t.Fatal(changed, err)
	}
	want := "{\n  \"a:x\": {\n    \"rejectedAt\": 8000,\n    \"acceptedAt\": 7000,\n    \"updatedAt\": 42\n  },\n  \"b:y\": {\n    \"rejectedAt\": 3000,\n    \"updatedAt\": 2\n  }\n}"
	if got := readLimits(t, dir); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	if changed, _ := RecordRejection(dir, "b:y", 3500, 43); changed {
		t.Fatal("larger than the bound")
	}
	if got := readLimits(t, dir); got != want {
		t.Fatal("an unchanged store is not rewritten")
	}
	changed, _ = RecordRejection(dir, "c:z", 20000, 44)
	if r, ok := RejectionAt(dir, "c:z"); !changed || !ok || r != 20000 {
		t.Fatal(changed, r, ok)
	}
	if w, ok := EffectiveContextWindow(ObservedLimits(dir), "c:z", 128000); !ok || w != 17000 {
		t.Fatalf("the compaction reader sees it: %v %v", w, ok)
	}
	if changed, err := RecordRejection("", "c:z", 1500, 1); changed || err != nil {
		t.Fatal("no data directory: nothing")
	}
}

func TestRecordRejectionNoFile(t *testing.T) {
	dir := limitsFile(t, "")
	if _, ok := RejectionAt(dir, "p:m"); ok {
		t.Fatal("no file, no entry")
	}
	if want, changes := ExpectRejection(dir, "p:m", 50000); want != 50000 || !changes {
		t.Fatal(want, changes)
	}
	if want, changes := ExpectRejection(dir, "p:m", 500); want != 0 || changes {
		t.Fatal(want, changes)
	}
	if changed, err := RecordRejection(dir, "p:m", 50000, 7); !changed || err != nil {
		t.Fatal(changed, err)
	}
	if got := readLimits(t, dir); got != "{\n  \"p:m\": {\n    \"rejectedAt\": 50000,\n    \"updatedAt\": 7\n  }\n}" {
		t.Fatal(got)
	}
	if want, changes := ExpectRejection(dir, "p:m", 60000); want != 50000 || changes {
		t.Fatal(want, changes)
	}
}
