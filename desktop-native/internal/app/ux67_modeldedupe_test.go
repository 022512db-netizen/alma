package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A model a provider reports twice, and a favourite saved twice, are
// listed once (after T3Code #31590).
func TestModelPickerListsDuplicateOnce(t *testing.T) {
	a := &App{}
	for _, id := range []string{"a", "b", "b", "c", "c"} {
		a.cmp.models = append(a.cmp.models, api.CmpModel{ProviderID: "p", ProviderName: "P", ID: id, Name: id})
	}
	a.favoriteModel = []string{"p:c", "p:c"}
	var keys []string
	for _, it := range a.cmpModelItems("p:a") {
		if it.m != nil {
			keys = append(keys, it.m.Key())
		}
	}
	want := []string{"p:c", "p:a", "p:b", "p:c"}
	if len(keys) != len(want) {
		t.Fatalf("rows %v, want %v", keys, want)
	}
	for i := range want {
		if keys[i] != want[i] {
			t.Fatalf("rows %v, want %v", keys, want)
		}
	}
}
