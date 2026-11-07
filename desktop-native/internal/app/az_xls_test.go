package app

import (
	"os"
	"strings"
	"testing"
)

// TestAzParseXls reads testdata/az_sample.xls (written by xlwt): shared
// strings across CONTINUE records, numbers, RK, booleans and a formula.
func TestAzParseXls(t *testing.T) {
	b, err := os.ReadFile("testdata/az_sample.xls")
	if err != nil {
		t.Fatal(err)
	}
	xl, err := azParseSheetFile(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(xl.sheets) != 2 || xl.sheets[0].name != "People" || xl.sheets[1].name != "Long" {
		t.Fatalf("sheets: %+v", xl.sheets)
	}
	got := xl.sheets[0].rows
	want := [][]string{
		{"Name", "Age", "Score", "Active", "Sum"},
		{"Ada", "36", "9.75", "true", ""}, // xlwt caches no formula result
		{"Grace 日本語", "85", "-1.5", "false", ""},
	}
	for r := range want {
		if strings.Join(got[r], "|") != strings.Join(want[r], "|") {
			t.Errorf("row %d: %q, want %q", r, got[r], want[r])
		}
	}
	long := xl.sheets[1].rows
	if len(long) != 800 || long[799][0] != "row 799 "+strings.Repeat("é", 799%7) {
		t.Errorf("long sheet: %d rows, last %q", len(long), long[len(long)-1])
	}
	if _, err := azParseSheetFile([]byte("not a sheet")); err == nil {
		t.Error("garbage parsed")
	}
}
