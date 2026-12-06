package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The bundled alma-guide skill is what the agent reads to explain Alma's
// own interface (Discord: humorce). It must name every Settings section and
// every default shortcut as the app has them, or the agent explains a layout
// that no longer exists.
func TestAlmaGuideSkillMatchesTheApp(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "electron", "skills", "bundled", "alma-guide", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	doc := string(b)
	for _, tab := range settingsTabs {
		if !strings.Contains(doc, "**"+tab.fallback+"**") {
			t.Errorf("alma-guide does not describe the Settings section %q", tab.fallback)
		}
	}
	arrows := strings.NewReplacer("ArrowUp", "↑", "ArrowDown", "↓")
	for _, k := range kbSConfigs {
		row := ""
		for _, line := range strings.Split(doc, "\n") {
			if strings.HasPrefix(line, "| ") && strings.Contains(line, k.label) {
				row = line
				break
			}
		}
		if row == "" {
			t.Errorf("alma-guide's shortcut table has no row for %q", k.label)
			continue
		}
		if !strings.Contains(row, arrows.Replace(k.mac)) {
			t.Errorf("alma-guide gives %q a shortcut other than %s: %s", k.label, k.mac, row)
		}
	}
}
