package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A folder of thousands of files builds only the rows near the view, and
// a reveal still reaches one far down (after T3Code #29996).
func TestFileTreeWindowsBigFolders(t *testing.T) {
	a, _ := liveApp()
	tt := ui.NewTester(a.View, 1300, 800)
	frames := func() {
		for i := 0; i < 4; i++ {
			tt.Advance(100 * time.Millisecond)
			tt.Frame()
		}
	}
	frames()
	s := a.artS()
	s.wsID, s.threadID = "w1", a.current
	a.artOpen(artTabFiles)
	frames()
	var tree []*api.ArtFileNode
	for i := 0; i < 3000; i++ {
		n := fmt.Sprintf("file%04d.go", i)
		tree = append(tree, &api.ArtFileNode{Name: n, Path: n, Type: "file"})
	}
	s.files.tree, s.files.loaded = tree, true
	frames()
	if _, ok := tt.Find("file0000.go"); !ok {
		t.Fatal("first row not built")
	}
	if _, ok := tt.Find("file2999.go"); ok {
		t.Fatal("the last of 3000 rows built while far out of view")
	}
	s.files.reveal = "file2999.go"
	frames()
	if _, ok := tt.Find("file2999.go"); !ok {
		t.Fatal("revealed row not built")
	}
	if _, ok := tt.Find("file0000.go"); ok {
		t.Fatal("the first row still built after scrolling to the end")
	}
}
