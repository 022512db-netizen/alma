package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestPjCrystalPrefillNoticeAndToastAboveModal(t *testing.T) {
	a, _ := liveApp()
	st := &a.pj().crystal
	st.id, st.shownID = "cry-1", "cry-1"
	st.drafts, st.wasFocused = map[string]string{}, map[string]bool{}
	st.detail = &api.PjCrystalDetail{
		PjCrystal:     api.PjCrystal{ID: "cry-1", Name: "ebpf", Stage: "candidate", Origin: "nucleus"},
		ChecklistSpec: []string{"definition", "includes"},
		Checklist: map[string]api.PjChecklistEntry{
			"includes": {Value: "low-overhead kernel tracing", Sources: []string{"turn:m1"}},
		},
		Materials: []api.PjCrystalMaterial{{ID: 1, Kind: "turn", Preview: "ebpf test"}},
	}
	st.prefillNotice = "材料里没有能填进空字段的内容。"
	a.showToast("Toast above crystal dialog")

	tt := ui.NewTester(a.View, 1200, 800)
	for i := 0; i < 6; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	if !tt.HasText("材料里没有能填进空字段的内容。") {
		t.Fatalf("inline crystal prefill notice missing from dialog: %q", tt.Texts())
	}
	if !tt.HasText("Toast above crystal dialog") {
		t.Fatalf("toast missing when crystal dialog is open: %q", tt.Texts())
	}
}
