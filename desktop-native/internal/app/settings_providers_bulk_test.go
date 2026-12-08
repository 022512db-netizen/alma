package app

import (
	"reflect"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestProvBulkModelIDs(t *testing.T) {
	shown := []provModel{{"id": "a"}, {"id": "b"}, {"id": "c"}}
	cases := []struct {
		name    string
		enabled []string
		invert  bool
		want    []string
	}{
		{"select all adds the shown ones after the enabled", []string{"x", "b"}, false, []string{"x", "b", "a", "c"}},
		{"invert flips the shown ones and keeps hidden ones", []string{"x", "b"}, true, []string{"x", "a", "c"}},
		{"invert of all shown leaves only hidden ones", []string{"a", "b", "c", "x"}, true, []string{"x"}},
		{"invert from none enables every shown one", nil, true, []string{"a", "b", "c"}},
		{"select all when all on is unchanged", []string{"a", "b", "c"}, false, []string{"a", "b", "c"}},
	}
	for _, tc := range cases {
		got := provBulkModelIDs(tc.enabled, shown, tc.invert)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
	if got := provBulkModelIDs([]string{"a"}, nil, true); !reflect.DeepEqual(got, []string{"a"}) {
		t.Errorf("nothing shown: got %v", got)
	}
}

func TestProvMagpieClaimsGatewayProvider(t *testing.T) {
	d := provPredefByID("magpie")
	if d == nil {
		t.Fatal("no magpie preset")
	}
	st := &provState{list: []api.ProvConfig{
		{ID: "x1", Name: "OpenAI", Type: "openai", BaseURL: "https://api.openai.com/v1"},
		{ID: "k8f2", Name: "magpie", Type: "openai", BaseURL: "http://127.0.0.1:3425/v1"},
	}}
	if got := st.forPredef(d); got == nil || got.ID != "k8f2" {
		t.Fatalf("magpie card claims %v, want k8f2", got)
	}
	for _, p := range st.customList() {
		if p.ID == "k8f2" {
			t.Fatal("magpie's provider still listed as custom")
		}
	}
	st.list[1].BaseURL = "http://192.168.1.9:3425/v1" // a magpie on another machine is the user's own
	if got := st.forPredef(d); got != nil {
		t.Fatalf("claimed a remote magpie: %v", got.ID)
	}
}

// A Magpie preset tried once and left off held the card, and the one
// Magpie wired up sat among the custom ones as a second "magpie"
// (Discord: Lifesign).
func TestProvMagpieCardTakesTheWorkingOne(t *testing.T) {
	d := provPredefByID("magpie")
	st := &provState{list: []api.ProvConfig{
		{ID: "magpie", Name: "Magpie", Type: "custom", BaseURL: "http://127.0.0.1:3425/v1"},
		{ID: "k8f2", Name: "magpie", Type: "openai", BaseURL: "http://127.0.0.1:3425/v1", Enabled: true},
	}}
	if got := st.forPredef(d); got == nil || got.ID != "k8f2" {
		t.Fatalf("magpie card shows %v, want the enabled k8f2", got)
	}
	if n := len(st.customList()); n != 0 {
		t.Fatalf("%d custom rows, want none", n)
	}
	st.list[0].Enabled = true // the card's own, once on, is the card's
	if got := st.forPredef(d); got == nil || got.ID != "magpie" {
		t.Fatalf("magpie card shows %v, want its own", got)
	}
	if c := st.customList(); len(c) != 1 || c[0].ID != "k8f2" {
		t.Fatalf("custom rows %v, want k8f2", c)
	}
	st.list[0].Enabled, st.list[1].Enabled = false, false // both off: the card's own
	if got := st.forPredef(d); got == nil || got.ID != "magpie" {
		t.Fatalf("both off: card shows %v, want its own", got)
	}
}
