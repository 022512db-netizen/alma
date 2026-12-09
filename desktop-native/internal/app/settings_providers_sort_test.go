package app

import (
	"strings"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// Ticking a model keeps the list still: enabled models lead in the order
// the provider was opened with, and lead afresh when it is opened again
// (Discord: Wakkana).
func TestProvModelsSortStaysWhileTicking(t *testing.T) {
	a := New()
	st := pageState[provState](&a.sw, "providers")
	prov := &api.ProvConfig{ID: "p1"}
	for _, id := range []string{"a", "b", "c", "d"} {
		prov.AvailableModels = append(prov.AvailableModels, provModel{"id": id, "name": id})
	}
	order := func() string {
		var ids []string
		for _, m := range st.provFiltered(prov) {
			ids = append(ids, provMID(m))
		}
		return strings.Join(ids, ",")
	}
	prov.Models = []string{"d"}
	if got := order(); got != "d,a,b,c" {
		t.Fatalf("opened: %s", got)
	}
	prov.Models = []string{"d", "c"}
	if got := order(); got != "d,a,b,c" {
		t.Fatalf("c ticked moved the list: %s", got)
	}
	prov.Models = []string{"c"}
	if got := order(); got != "d,a,b,c" {
		t.Fatalf("d unticked moved the list: %s", got)
	}
	prov.Models = []string{"c", "e"} // added by hand: shows with the enabled ones
	if got := order(); got != "d,e,a,b,c" {
		t.Fatalf("added model: %s", got)
	}
	a.provSortAfresh("providers")
	if got := order(); got != "c,e,a,b,d" {
		t.Fatalf("opened again: %s", got)
	}
}
