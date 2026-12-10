package app

import "testing"

func TestHdsParseLanded(t *testing.T) {
	l, ok := hdsParseLanded(map[string]any{"state": "ahead", "branch": "feature", "base": "origin/main", "ahead": 3.0, "changes": 0.0})
	if !ok || l != (hdsLanded{State: "ahead", Branch: "feature", Base: "origin/main", Ahead: 3}) {
		t.Fatalf("ahead: %+v %v", l, ok)
	}
	for _, v := range []any{nil, map[string]any{}, map[string]any{"state": "weird"}} {
		if _, ok := hdsParseLanded(v); ok {
			t.Fatalf("%v parsed", v)
		}
	}
}

func TestHdsLandedShown(t *testing.T) {
	for _, tc := range []struct {
		state string
		hasPR bool
		want  bool
	}{
		{"landed", false, true},
		{"ahead", false, true},
		{"dirty", false, true},
		// A PR's badge tells open (unmerged) and merged already.
		{"ahead", true, false},
		{"landed", true, false},
		{"dirty", true, true},
	} {
		if got := hdsLandedShown(hdsLanded{State: tc.state}, tc.hasPR); got != tc.want {
			t.Errorf("%s pr=%v: %v", tc.state, tc.hasPR, got)
		}
	}
}

func TestHdsLandedTip(t *testing.T) {
	if got := hdsLandedTip(hdsLanded{State: "ahead", Base: "origin/main", Ahead: 2}); got != "Not merged into origin/main: 2 commits ahead" {
		t.Fatal(got)
	}
	if got := hdsLandedTip(hdsLanded{State: "dirty", Base: "origin/main", Changes: 4}); got != "Uncommitted changes in 4 files, not in origin/main yet" {
		t.Fatal(got)
	}
}
