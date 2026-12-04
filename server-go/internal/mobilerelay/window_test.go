package mobilerelay

import (
	"sort"
	"testing"
	"time"
)

// runWindow keeps the window full over a link with rtt of path delay and rate
// bytes/ms of bottleneck bandwidth, and returns the window after d.
func runWindow(rtt time.Duration, rate float64, d time.Duration) *responseWindow {
	const chunk = 32 * 1024
	t := time.Unix(0, 0)
	start := t
	w := newResponseWindow(func() time.Time { return t })
	linkFreeAt := t
	type ack struct {
		at time.Time
		n  int
	}
	var acks []ack
	for t.Sub(start) < d {
		for w.hasRoom() {
			w.onSent(chunk)
			s := t.Add(rtt / 2)
			if linkFreeAt.After(s) {
				s = linkFreeAt
			}
			linkFreeAt = s.Add(time.Duration(float64(chunk) / rate * float64(time.Millisecond)))
			acks = append(acks, ack{linkFreeAt.Add(rtt / 2), chunk})
		}
		sort.Slice(acks, func(i, j int) bool { return acks[i].at.Before(acks[j].at) })
		next := acks[0]
		acks = acks[1:]
		t = next.at
		w.onAck(next.n)
	}
	return w
}

func TestResponseWindowGrowsOnAFarFastLink(t *testing.T) {
	if w := runWindow(400*time.Millisecond, 10_000, 10*time.Second); w.bytes != responseWindowMax {
		t.Fatalf("window = %d, want %d", w.bytes, responseWindowMax)
	}
}

func TestResponseWindowStaysAtTheFloorWhenBytesQueue(t *testing.T) {
	if w := runWindow(60*time.Millisecond, 100, 20*time.Second); w.bytes != ResponseWindowBytes {
		t.Fatalf("window = %d, want %d", w.bytes, ResponseWindowBytes)
	}
}

func TestResponseWindowSettlesOnAMediumLink(t *testing.T) {
	w := runWindow(200*time.Millisecond, 2_000, 20*time.Second)
	if w.bytes <= ResponseWindowBytes || w.bytes >= responseWindowMax {
		t.Fatalf("window = %d, want between %d and %d", w.bytes, ResponseWindowBytes, responseWindowMax)
	}
}

func TestResponseWindowIgnoresOverAck(t *testing.T) {
	w := newResponseWindow(nil)
	w.onSent(100)
	w.onAck(1000)
	w.onSent(100)
	if w.unacked() != 100 {
		t.Fatalf("unacked = %d, want 100", w.unacked())
	}
}
