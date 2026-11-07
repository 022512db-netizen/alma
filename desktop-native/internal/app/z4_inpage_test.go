package app

import (
	"testing"
	"time"
)

func TestZ4InPageOnce(t *testing.T) {
	clock := time.Unix(0, 0)
	now := func() time.Time { return clock }
	var got []string
	settled := 0
	f := z4InPageOnce(true, now, func(u string) { got = append(got, u) }, func() { settled++ })
	step := func(u string, d time.Duration) { clock = clock.Add(d); f(u) }
	step("/a", 0)
	step("/a", 10*time.Millisecond) // WebView2's repeat
	step("/a", 10*time.Millisecond) // a real second replaceState
	step("/a", 10*time.Millisecond) // and its repeat
	step("/b", 10*time.Millisecond)
	step("/c", 10*time.Millisecond) // /b's repeat never came
	step("/c", time.Second)         // too late to be a repeat
	if want := []string{"/a", "/a", "/b", "/c", "/c"}; len(got) != len(want) || settled != 2 {
		t.Fatalf("events %v settled %d", got, settled)
	} else {
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("events %v", got)
			}
		}
	}
	var plain []string
	g := z4InPageOnce(false, now, func(u string) { plain = append(plain, u) }, nil)
	g("/a")
	g("/a")
	if len(plain) != 2 {
		t.Fatalf("unpaired engine: %v", plain)
	}
}
