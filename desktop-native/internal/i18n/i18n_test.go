package i18n

import (
	"bytes"
	"os"
	"testing"
)

func TestT(t *testing.T) {
	if got := T("settings.general.title", ""); got != "General" {
		t.Errorf("general = %q", got)
	}
	SetLanguage("zh-CN")
	defer SetLanguage("en")
	if got := T("settings.general.title", ""); got == "General" || got == "" {
		t.Errorf("zh general = %q", got)
	}
	if got := T("no.such.key", "Fallback"); got != "Fallback" {
		t.Errorf("fallback = %q", got)
	}
}

// The embedded copies must match the renderer's (scripts/sync-locales.sh).
func TestLocalesInSync(t *testing.T) {
	for _, f := range []string{"en", "ja", "zh"} {
		src, err := os.ReadFile("../../../shared/locales/" + f + ".json")
		if err != nil {
			t.Skip("renderer sources not present")
		}
		own, _ := files.ReadFile("locales/" + f + ".json")
		if !bytes.Equal(src, own) {
			t.Errorf("%s.json differs from shared/locales; run scripts/sync-locales.sh", f)
		}
	}
}
