package server

import (
	"testing"
	"time"
)

func TestLaterRunsOnceForABurstAndAgainForTheNext(t *testing.T) {
	ran := make(chan struct{}, 10)
	tell := later(20*time.Millisecond, func() { ran <- struct{}{} })
	for round := range 2 {
		for range 5 {
			tell()
		}
		select {
		case <-ran:
		case <-time.After(5 * time.Second):
			t.Fatalf("round %d: a change was never told", round)
		}
		select {
		case <-ran:
			t.Fatalf("round %d: one burst was told twice", round)
		case <-time.After(80 * time.Millisecond):
		}
	}
}
