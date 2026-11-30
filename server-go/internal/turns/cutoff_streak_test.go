package turns

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// cutOffStopMessage and maxCutOffContinues are electron/cutOffStreak.ts's.
func TestCutOffStopMessageMirrorsNode(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "..", "electron", "cutOffStreak.ts"))
	if err != nil {
		t.Skip("electron/cutOffStreak.ts not here:", err)
	}
	m := regexp.MustCompile("return `The \\$\\{tool\\} call was cut off \\$\\{times\\} times in a row(.*)`;").FindSubmatch(src)
	if m == nil {
		t.Fatal("cutOffStopMessage's text not found in cutOffStreak.ts")
	}
	if got, want := cutOffStopMessage("Bash", 3), "The Bash call was cut off 3 times in a row"+string(m[1]); got != want {
		t.Fatalf("cutOffStopMessage = %q\nNode's    %q", got, want)
	}
	if !strings.Contains(string(src), "MAX_CUT_OFF_CONTINUES = 2;") || maxCutOffContinues != 2 {
		t.Fatalf("maxCutOffContinues %d differs from Node's", maxCutOffContinues)
	}
}
