package app

import (
	"slices"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// Settings › Agents shows the shipped roster in the UI language; what
// someone wrote, and custom agents, show as written.
func TestAgShownLocalizesUntouchedBuiltIns(t *testing.T) {
	prev := i18n.Language()
	defer i18n.SetLanguage(prev)
	i18n.SetLanguage("zh")
	d, _ := agDefault("product-manager")
	got := agShown(d.clone())
	if got.name != "产品经理" || got.summary == d.summary || !slices.Equal(got.focus, []string{"需求梳理", "范围控制", "路线图", "验收标准"}) {
		t.Fatalf("built-in in zh = %q / %q / %q", got.name, got.summary, got.focus)
	}
	if agMode("Plan").label != "规划" {
		t.Fatalf("mode label = %q", agMode("Plan").label)
	}
	for _, def := range agDefaults {
		if s := agShown(def.clone()); s.name == def.name || s.summary == def.summary || slices.Equal(s.focus, def.focus) {
			t.Errorf("%s not translated: %+v", def.id, s)
		}
	}

	edited := d.clone()
	edited.name, edited.focus = "PM", []string{"pricing"}
	got = agShown(edited)
	if got.name != "PM" || !slices.Equal(got.focus, []string{"pricing"}) || got.summary == d.summary {
		t.Fatalf("edited fields must stay, untouched ones translate: %+v", got)
	}

	custom := agProfile{id: "designer", name: "Designer", summary: d.summary}
	if agShown(custom).name != "Designer" {
		t.Fatal("a profile not marked built-in is shown as written")
	}

	i18n.SetLanguage("en")
	if got := agShown(d.clone()); got.name != d.name || got.summary != d.summary || !slices.Equal(got.focus, d.focus) {
		t.Fatalf("en must match the stored defaults: %+v", got)
	}
}
