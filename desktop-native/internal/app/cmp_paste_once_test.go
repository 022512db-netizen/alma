package app

import (
	"testing"
	"time"
)

// One Cmd+V that reaches the composer by two routes attaches once; a
// second press, another image or another composer attaches again.
func TestCmpPasteOnce(t *testing.T) {
	now := time.Unix(1000, 0)
	cmpPasteNow = func() time.Time { return now }
	defer func() { cmpPasteNow = time.Now }()
	a := &App{}
	img := []byte("png bytes")
	if a.cmpPasteAgain("", img) {
		t.Fatal("first paste taken as a repeat")
	}
	if !a.cmpPasteAgain("", img) {
		t.Fatal("the same paste delivered twice attached twice")
	}
	now = now.Add(50 * time.Millisecond)
	if !a.cmpPasteAgain("", img) {
		t.Fatal("the same paste, a frame later, attached twice")
	}
	if a.cmpPasteAgain("", []byte("another image")) {
		t.Fatal("another image was dropped")
	}
	if a.cmpPasteAgain("t1", []byte("another image")) {
		t.Fatal("the same image into another composer was dropped")
	}
	now = now.Add(time.Second)
	if a.cmpPasteAgain("t1", []byte("another image")) {
		t.Fatal("a second press of Cmd+V was dropped")
	}
}
