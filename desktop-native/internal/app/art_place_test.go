package app

// Switching files keeps each one's scroll place: a file opened again comes
// back where it was left, a new one at the top (after T3Code's file tabs).

import "testing"

func TestArtFilePlaces(t *testing.T) {
	a, _ := liveApp()
	s := &artState{}
	st := &s.files
	a.artLoadFile(s, "a.go", false)
	st.codeScroll.X, st.codeScroll.Y, st.mdScroll.Y = 12, 500, 0
	a.artLoadFile(s, "b.md", false)
	if st.codeScroll.Y != 0 || st.codeScroll.X != 0 || st.mdScroll.Y != 0 {
		t.Fatalf("b.md opened at %v,%v md %v", st.codeScroll.X, st.codeScroll.Y, st.mdScroll.Y)
	}
	st.mdScroll.Y = 240
	a.artLoadFile(s, "a.go", false)
	if st.codeScroll.X != 12 || st.codeScroll.Y != 500 || st.mdScroll.Y != 0 {
		t.Fatalf("a.go back at %v,%v md %v", st.codeScroll.X, st.codeScroll.Y, st.mdScroll.Y)
	}
	a.artLoadFile(s, "a.go", false) // a reload keeps the place
	if st.codeScroll.Y != 500 {
		t.Fatalf("reload moved to %v", st.codeScroll.Y)
	}
	a.artLoadFile(s, "b.md", false)
	if st.mdScroll.Y != 240 {
		t.Fatalf("b.md back at md %v", st.mdScroll.Y)
	}
}
