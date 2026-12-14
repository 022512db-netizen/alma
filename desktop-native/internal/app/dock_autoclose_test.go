package app

import "testing"

// WuSix (Discord): closing the last browser page, or the file a chat
// opened, closes the dock; with something left, it stays.
func TestDockClosesWithItsLastPage(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", t.TempDir()+"/ui-prefs.json")
	a, _ := liveApp()
	s := a.artS()
	s.open, s.wsID, s.tab = true, "ws-a", artTabPreview
	w := a.bpWorkspace("ws-a")
	t1 := a.bpOpenURL(w, "https://a.example/", "user")
	a.bpNewTab(w, "")
	t2 := a.bpOpenURL(w, "https://b.example/", "user")

	a.bpUserClose(w, t1.id)
	if !s.open {
		t.Fatal("a page is still open, yet the dock closed")
	}
	a.bpUserClose(w, t2.id)
	if s.open {
		t.Fatalf("the last page closed, the dock stays open (tabs %d)", len(w.tabs))
	}

	// An agent's close leaves the dock alone.
	a.artSetOpen(true)
	t3 := a.bpOpenURL(w, "https://c.example/", "agent")
	a.bpClose(w, t3.id)
	if !s.open {
		t.Fatal("an agent's close closed the dock")
	}
}

func TestDockClosesWithChatFile(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", t.TempDir()+"/ui-prefs.json")
	a, _ := liveApp()
	s := a.artS()
	s.open, s.wsID, s.tab = true, "ws-a", artTabFiles

	s.files.view.path, s.explorerCollapsed = "README.md", false
	a.artUserCloseFile(s)
	if !s.open {
		t.Fatal("the explorer is out, yet closing the file closed the dock")
	}

	s.files.view.path, s.explorerCollapsed = "README.md", true
	a.artUserCloseFile(s)
	if s.open {
		t.Fatal("a chat's file closed with nothing left, the dock stays open")
	}
}
