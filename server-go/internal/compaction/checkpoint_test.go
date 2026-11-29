package compaction

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// TestFinalizeSummaryCases runs the cases electron/compaction-checkpoint.test.ts runs.
func TestFinalizeSummaryCases(t *testing.T) {
	raw, err := os.ReadFile("testdata/checkpoint_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name, Summary, Previous, Want string
		Facts, Rules                  []string
		Restored                      int
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("no cases")
	}
	for _, c := range cases {
		got, restored := FinalizeSummaryWith(c.Summary, c.Previous, c.Facts, c.Rules)
		if got != c.Want || restored != c.Restored {
			t.Errorf("%s: got %d restored\n%s\nwant %d\n%s", c.Name, restored, got, c.Restored, c.Want)
		}
		if again, n := FinalizeSummary(got, c.Previous); again != got || n != 0 {
			t.Errorf("%s: not idempotent", c.Name)
		}
	}
}

// TestSummarySectionsMatchTS: the Go list and the TS list are one list, and
// the prompt names every heading in that order.
func TestSummarySectionsMatchTS(t *testing.T) {
	raw, err := os.ReadFile("../../../electron/compaction-checkpoint.ts")
	if err != nil {
		t.Skipf("no TS source: %v", err)
	}
	quoted := make([]string, len(SummarySections))
	for i, s := range SummarySections {
		quoted[i] = "'" + s + "'"
	}
	if !strings.Contains(string(raw), "SUMMARY_SECTIONS = ["+strings.Join(quoted, ", ")+"]") {
		t.Error("SummarySections differs from SUMMARY_SECTIONS")
	}
	for _, p := range []string{Text().System, Text().Update} {
		at := 0
		for _, s := range SummarySections {
			i := strings.Index(p[at:], "\n## "+s+"\n")
			if i < 0 {
				t.Fatalf("prompt lacks ## %s (in order)", s)
			}
			at += i + 1
		}
	}
}
