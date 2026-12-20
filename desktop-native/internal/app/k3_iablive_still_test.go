package app

import (
	"testing"
	"time"
)

// After a page change the loaded page reaches the phone as a JPEG too, not
// only the blank first capture (Discord: EC): JPEGs go along with the video
// for k3LiveStillFor, one per k3LiveStillGap, and one the gap held back
// still goes after the window.
func TestK3LiveStillWindow(t *testing.T) {
	t0 := time.Now()
	ss := &k3LiveSess{still: true, stillUntil: t0.Add(k3LiveStillFor)}
	take := func(at time.Duration) (bool, bool) {
		still, owed := ss.stillDue(t0.Add(at))
		if still {
			ss.stillAt, ss.stillOwed = t0.Add(at), false
		} else {
			ss.stillOwed = owed
		}
		return still, owed
	}
	if still, _ := take(0); !still {
		t.Fatal("first capture after the change is not a JPEG")
	}
	if still, owed := take(66 * time.Millisecond); still || !owed {
		t.Fatalf("capture inside the gap: still %v owed %v", still, owed)
	}
	if still, _ := take(k3LiveStillGap); !still {
		t.Fatal("the loaded page, a gap later, is not a JPEG")
	}
	// Late in the window: held back, then owed past its end.
	ss.stillAt = t0.Add(k3LiveStillFor - 50*time.Millisecond)
	if still, owed := take(k3LiveStillFor - 10*time.Millisecond); still || !owed {
		t.Fatalf("capture inside the gap at the window's end: still %v owed %v", still, owed)
	}
	if still, _ := take(k3LiveStillFor + k3LiveStillGap); !still {
		t.Fatal("the picture the gap held back never went")
	}
	if still, owed := take(k3LiveStillFor + 2*k3LiveStillGap); still || owed {
		t.Fatalf("after the window: still %v owed %v", still, owed)
	}
}
