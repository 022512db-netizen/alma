package app

import "testing"

type ge1FakeStager struct {
	staged         bool
	quit, relaunch int
}

func (f *ge1FakeStager) Staged() bool        { return f.staged }
func (f *ge1FakeStager) MarkQuit() error     { f.quit++; return nil }
func (f *ge1FakeStager) MarkRelaunch() error { f.relaunch++; return nil }

func TestGe1QuitState(t *testing.T) {
	for _, c := range []struct {
		name   string
		steps  string // b before-quit, w will-quit
		staged bool
		want   bool
	}{
		{"normal quit", "bw", true, true},
		{"nothing staged", "bw", false, false},
		{"session end: loop stopped without the quit sequence", "", true, false},
		{"quit prevented, then the session ended", "b", true, false},
		{"will-quit prevented, retried and prevented at before-quit", "bwb", true, false},
		{"prevented once, then quit", "bbw", true, true},
	} {
		var s ge1QuitState
		for _, step := range c.steps {
			if step == 'b' {
				s.beforeQuit()
			} else {
				s.willQuit()
			}
		}
		f := &ge1FakeStager{staged: c.staged}
		got := s.quit(f)
		if got != c.want || (f.quit == 1) != c.want || f.relaunch != 0 {
			t.Errorf("%s: quit=%v marks=%d/%d", c.name, got, f.quit, f.relaunch)
		}
	}
	var s ge1QuitState
	s.willQuit()
	if s.quit(nil) {
		t.Error("no updater")
	}
}

func TestGe1RelaunchStaged(t *testing.T) {
	quits := 0
	f := &ge1FakeStager{}
	if ge1RelaunchStaged(f, func() { quits++ }) || quits != 0 || f.relaunch != 0 {
		t.Fatal("relaunched through the helper with nothing staged")
	}
	f.staged = true
	if !ge1RelaunchStaged(f, func() { quits++ }) || quits != 1 || f.relaunch != 1 || f.quit != 0 {
		t.Fatalf("staged: quits=%d marks=%d/%d", quits, f.quit, f.relaunch)
	}
	if ge1RelaunchStaged(nil, func() { quits++ }) {
		t.Fatal("no updater")
	}
}
