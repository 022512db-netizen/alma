package app

import "testing"

// Every bundled devicon parses, and the languages Electron shows icons
// for resolve to one.
func TestDevicons(t *testing.T) {
	ents, err := deviconFS.ReadDir("devicons")
	if err != nil || len(ents) < 70 {
		t.Fatalf("devicons: %d, %v", len(ents), err)
	}
	for _, lang := range []string{"go", "TS", "python", "bash", "json", "rust", "tsx", "yaml"} {
		if langIcon(lang) == nil {
			t.Errorf("%s: no icon", lang)
		}
	}
	for _, lang := range []string{"text", "django", "graphql", ""} {
		if langIcon(lang) != nil {
			t.Errorf("%s: unexpected icon", lang)
		}
	}
	missing := 0
	for _, name := range languageIconMap {
		if _, err := deviconFS.ReadFile("devicons/" + name + ".svg"); err != nil {
			missing++
			continue
		}
		if langIcon(firstKeyFor(name)) == nil {
			t.Errorf("devicon %s does not parse", name)
		}
	}
	if missing > 12 {
		t.Errorf("%d mapped names missing", missing)
	}
}

func firstKeyFor(name string) string {
	for k, v := range languageIconMap {
		if v == name {
			return k
		}
	}
	return ""
}
