package app

import (
	"testing"
	"time"
)

func TestExtShouldFetch(t *testing.T) {
	extLive.at, extLive.asked = time.Time{}, nil
	now := time.Now()
	if extShouldFetch("", false, false, now) {
		t.Fatal("no id must not fetch")
	}
	if extShouldFetch("a", true, false, now) {
		t.Fatal("a listed thread must not fetch")
	}
	if extShouldFetch("a", false, true, now) {
		t.Fatal("a deleted thread must not fetch")
	}
	if !extShouldFetch("a", false, false, now) {
		t.Fatal("a new bot thread must fetch the list")
	}
	if extShouldFetch("a", false, false, now.Add(5*time.Second)) {
		t.Fatal("one fetch per thread")
	}
	if extShouldFetch("b", false, false, now.Add(200*time.Millisecond)) {
		t.Fatal("at most one fetch a second")
	}
	if !extShouldFetch("b", false, false, now.Add(2*time.Second)) {
		t.Fatal("another new thread fetches after the second")
	}
}
