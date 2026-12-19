package app

import (
	"reflect"
	"testing"
)

// A plugin's status bar item shows beside the thread its hook was about,
// not in every split pane (Discord: tangcuyu).
func TestQwPlItemHere(t *testing.T) {
	panes := []string{"a", "b"}
	for _, tc := range []struct {
		thread, current string
		want            bool
	}{
		{"a", "a", true},  // routed, about itself
		{"a", "b", false}, // the pane beside it
		{"b", "b", true},  // the pane's own numbers
		{"b", "a", false}, // not in the routed one then
		{"x", "a", true},  // a thread not on screen: the routed one
		{"x", "b", false},
		{"", "a", true}, // set outside a hook
		{"", "b", false},
	} {
		if got := qwPlItemHere(tc.thread, tc.current, "a", panes); got != tc.want {
			t.Errorf("qwPlItemHere(%q, %q) = %v, want %v", tc.thread, tc.current, got, tc.want)
		}
	}
	// No split: always shown.
	if !qwPlItemHere("x", "a", "a", nil) {
		t.Error("no split: item hidden")
	}
}

func TestW8ActivationOrderRoutedLast(t *testing.T) {
	// A split opens: both panes, the routed one last.
	got := w8ActivationOrder([]string{"a", "b"}, map[string]bool{}, "a", true)
	if want := []string{"b", "a"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("new split: got %v, want %v", got, want)
	}
	// Routing moves to a pane already open: it is activated again, alone.
	got = w8ActivationOrder([]string{"a", "b"}, map[string]bool{"a": true, "b": true}, "b", true)
	if want := []string{"b"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("routed moved: got %v, want %v", got, want)
	}
	// A pane added beside the same routed one: the new pane, then routed again.
	got = w8ActivationOrder([]string{"a", "b", "c"}, map[string]bool{"a": true, "b": true}, "a", false)
	if want := []string{"c", "a"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("pane added: got %v, want %v", got, want)
	}
	// Nothing new: nothing sent.
	if got = w8ActivationOrder([]string{"a", "b"}, map[string]bool{"a": true, "b": true}, "a", false); len(got) != 0 {
		t.Fatalf("unchanged: got %v", got)
	}
}
