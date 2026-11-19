package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestSbFavoriteSelected(t *testing.T) {
	a := &App{threads: []api.Thread{{ID: "a", IsFavorited: true, IsFavoritePinned: true}, {ID: "b"}, {ID: "c"}}}
	ids := []string{"a", "b"}
	if a.sbAllFavorited(ids) || a.sbAllFavorited(nil) {
		t.Fatal("b is not a favorite; nothing is not all favorites")
	}
	// A mixed pick stars the rest and leaves a (and its card pin) alone.
	a.sbFavoriteSelected(ids)
	if !a.threads[0].IsFavorited || !a.threads[0].IsFavoritePinned || !a.threads[1].IsFavorited || a.threads[2].IsFavorited {
		t.Fatalf("favorite: %+v", a.threads)
	}
	if !a.sbAllFavorited(ids) || sbSelFavLabel(true) == sbSelFavLabel(false) {
		t.Fatal("all favorites now; the label turns to Unfavorite")
	}
	// All favorites: the button takes them all out, the card pin with them.
	a.sbFavoriteSelected(ids)
	if a.threads[0].IsFavorited || a.threads[0].IsFavoritePinned || a.threads[1].IsFavorited {
		t.Fatalf("unfavorite: %+v", a.threads)
	}
}
