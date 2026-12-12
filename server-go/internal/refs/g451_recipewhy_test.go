package refs

import (
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G451: a recipes route handed to Node says why.
func TestG451RecipeWhy(t *testing.T) {
	_, g, _ := testService(t)
	t.Setenv("ALMA_NODE_RECIPES", "1")
	for _, c := range [][4]string{
		{"GET", "/api/refs/recipes?threadId=t", "", "recipes in Node"},
		{"POST", "/api/refs/recipes/state", `{"threadId":"t","recipeId":"r","state":"dismissed"}`, "recipes in Node"},
	} {
		if _, _, err := call(t, g, c[0], c[1], c[2]); httpx.DeferWhy(err) != c[3] || !errors.Is(err, httpx.ErrDefer) {
			t.Errorf("%s %s: %v", c[0], c[1], err)
		}
	}
	t.Setenv("ALMA_NODE_RECIPES", "")
	if _, _, err := call(t, g, "POST", "/api/refs/recipes/state", `{"threadId":7,"recipeId":"r","state":"dismissed"}`); httpx.DeferWhy(err) != "id not a string" {
		t.Errorf("number id: %v", err)
	}

	msg := jsonx.NewObject()
	msg.Set("parts", 3.0)
	if _, err := recipeParts(msg); httpx.DeferWhy(err) != "recipes: parts not an array" {
		t.Errorf("parts: %v", err)
	}
	if _, err := partObject(nil); httpx.DeferWhy(err) != "recipes: null part" {
		t.Errorf("part: %v", err)
	}
	if err := recipeDefer(httpx.DeferBecause("x"), "other"); httpx.DeferWhy(err) != "x" {
		t.Errorf("own why: %v", err)
	}
	if err := recipeDefer(errors.New("disk I/O"), "read error"); httpx.DeferWhy(err) != "read error" || !errors.Is(err, httpx.ErrDefer) {
		t.Errorf("plain error: %v", err)
	}
}
