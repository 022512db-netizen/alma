package recorder

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The cache is shared with Node only while the sources are its own, byte
// for byte (compileSwift compares the text beside the binary): a drift here
// rebuilds every helper at the next launch, and the G24 contract run's
// seeded stand-ins would be replaced by real ones.
func TestSwiftSourcesMatchNode(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..", "electron", "services")
	for _, c := range []struct{ file, decl, name string }{
		{"activityRecorderService.ts", "const OCR_SWIFT_SOURCE = `", "alma-ocr"},
		{"activityRecorderService.ts", "const INPUT_MONITOR_SWIFT_SOURCE = `", "alma-input-monitor"},
		{"browserAppleScript.ts", "export const BROWSER_TAB_SWIFT_SOURCE = `", "alma-browser-tab"},
	} {
		b, err := os.ReadFile(filepath.Join(root, c.file))
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		i := strings.Index(s, c.decl)
		if i < 0 {
			t.Fatalf("%s: %s not found", c.file, c.decl)
		}
		s = s[i+len(c.decl):]
		j := strings.Index(s, "\n`;")
		if j < 0 {
			t.Fatalf("%s: end of %s not found", c.file, c.decl)
		}
		lit := s[:j+1]
		// The literals use no ${} and no escape but \\.
		if strings.Contains(lit, "${") || strings.Contains(strings.ReplaceAll(lit, `\\`, ""), `\`) {
			t.Fatalf("%s: a template feature this test does not evaluate", c.name)
		}
		if got := SwiftSources()[c.name]; got != strings.ReplaceAll(lit, `\\`, `\`) {
			t.Errorf("%s differs from Node's", c.name)
		}
	}
}
