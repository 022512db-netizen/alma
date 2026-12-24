package app

import (
	"reflect"
	"slices"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// Every feature is checked on its own; the unchecked ones are
// general.hiddenFeatures, a newer Alma's ids kept (X: @Ecc1esia_).
func TestHiddenFeatures(t *testing.T) {
	a := &App{settingsTree: map[string]any{"general": map[string]any{}}}
	seen := map[string]bool{}
	for _, g := range featGroups {
		for _, it := range g.items {
			if seen[it.id] {
				t.Errorf("%s is listed twice", it.id)
			}
			seen[it.id] = true
			if !a.featOn(it.id) {
				t.Errorf("%s is hidden before anyone hid it", it.id)
			}
			for _, key := range []string{it.key, g.key} {
				if i18n.T(key, "") == "" {
					t.Errorf("no string %s", key)
				}
			}
		}
	}
	for tab, f := range artTabFeature {
		if !seen[f] {
			t.Errorf("tab %s: %s has no check", tab, f)
		}
	}
	for _, f := range pmFeats {
		if !seen[f] {
			t.Errorf("menu: %s has no check", f)
		}
	}

	s := &settingsWindow{}
	if !s.atDefault(hiddenFeaturesPath) {
		t.Error("a fresh profile is not at the default")
	}
	s.set(hiddenFeaturesPath, []any{"fromTheFuture", 3, featGallery})
	s.set(hiddenFeaturesPath, agentSkillsToggled(s.hiddenFeatures(), featBots))
	s.set(hiddenFeaturesPath, agentSkillsToggled(s.hiddenFeatures(), featGallery))
	if got := s.hiddenFeatures(); !reflect.DeepEqual(got, []string{"fromTheFuture", featBots}) {
		t.Fatalf("stored: %v", got)
	}
	if n := featHiddenCount(s.hiddenFeatures()); n != 1 {
		t.Errorf("%d hidden, want 1: a feature this build lacks is not counted", n)
	}
	if !slices.Contains(settingsResetPaths["general"], hiddenFeaturesPath) {
		t.Error("Restore defaults leaves the features hidden")
	}

	a.settingsTree["general"].(map[string]any)["hiddenFeatures"] = s.get(hiddenFeaturesPath)
	if a.featOn(featBots) || !a.featOn(featGallery) {
		t.Error("the app does not follow the stored list")
	}
	kid := &App{settingsTree: map[string]any{}}
	kid.rc.parent = a
	if kid.featOn(featBots) || !kid.featOn(featGallery) {
		t.Error("a remote chat does not follow this computer's list")
	}
}

// A hidden feature's tabs leave the side panel, the one it shows only once
// it is closed; Files always stays.
func TestHiddenFeatureDockTabs(t *testing.T) {
	s := &artState{}
	ids := func() (out []string) {
		for _, t := range s.tabs() {
			out = append(out, t.id)
		}
		return
	}
	if got, want := ids(), []string{artTabFiles, artTabDiff, artTabCommit, artTabTerminal, artTabPreview, artTabOutputs, artTabSideChat}; !reflect.DeepEqual(got, want) {
		t.Fatalf("all shown: %v, want %v", got, want)
	}
	s.featHidden = []any{featGit, featTerminal, featSideChat, "files"}
	if got, want := ids(), []string{artTabFiles, artTabPreview, artTabOutputs}; !reflect.DeepEqual(got, want) {
		t.Fatalf("hidden: %v, want %v", got, want)
	}
	s.open, s.tab = true, artTabTerminal
	if got, want := ids(), []string{artTabFiles, artTabTerminal, artTabPreview, artTabOutputs}; !reflect.DeepEqual(got, want) {
		t.Fatalf("open on a hidden one: %v, want %v", got, want)
	}
	s.open = false
	if got := ids(); slices.Contains(got, artTabTerminal) {
		t.Fatalf("closed: %v still has the terminal", got)
	}
}
