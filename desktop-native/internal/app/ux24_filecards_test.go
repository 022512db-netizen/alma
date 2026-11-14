package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// A message that is only a file stands without a bubble, its card saying
// the file's type and size; a file with words keeps the bubble.
func TestUx24FileCards(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "report.pdf")
	if err := os.WriteFile(path, make([]byte, 2048), 0o644); err != nil {
		t.Fatal(err)
	}
	pdf := api.Part{Type: "file", MediaType: "application/pdf", Filename: "notes.pdf", URL: "data:application/pdf;base64,AAAAAA=="}
	only := &api.Message{ID: "m1", Message: api.UIMessage{ID: "m1", Role: "user", Parts: []api.Part{pdf}}}
	paths := &api.Message{ID: "m2", Message: api.UIMessage{ID: "m2", Role: "user", Parts: []api.Part{{Type: "text", Text: path}}}}
	worded := &api.Message{ID: "m3", Message: api.UIMessage{ID: "m3", Role: "user", Parts: []api.Part{{Type: "text", Text: "read this"}, pdf}}}
	if !ux24AttachOnly(only) || !ux24AttachOnly(paths) || ux24AttachOnly(worded) {
		t.Fatal("attachments-only misread")
	}
	if got := ux24DataSize(pdf.URL); got != 4 {
		t.Fatalf("data size %d, want 4", got)
	}

	a, _ := liveApp()
	p := theme.Light()
	ts := a.state("t1")
	for _, tc := range []struct {
		m    *api.Message
		meta string
	}{{only, "PDF · 4 B"}, {paths, "PDF · 2 KB"}} {
		tt := ui.NewTester(func(c *ui.Context) { a.mzUserBubble(c, p, ts, tc.m) }, 800, 300)
		tt.Frame()
		if _, ok := tt.Find(tc.meta); !ok {
			t.Fatalf("%s: no %q under the name", tc.m.ID, tc.meta)
		}
	}
}
