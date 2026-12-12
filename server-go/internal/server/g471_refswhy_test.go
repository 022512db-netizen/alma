package server

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G471: the refs section's give-back reaches the wake with its phrase.
func TestG471RefsPromptWhy(t *testing.T) {
	ans := jsonx.NewObject()
	ans.Set("fallback", "turnrefs: node: ref kind skill")
	why := promptFallbackWhy("refs", ans)
	if why != "ref kind skill" {
		t.Fatalf("why: %q", why)
	}
	if got := promptKind("refs: " + why); got != "prompt refs: ref kind skill" {
		t.Fatalf("kind: %q", got)
	}
	if promptFallbackWhy("skills", ans) != "" || promptFallbackWhy("refs", nil) != "" {
		t.Fatal("other section")
	}
	ans.Set("fallback", "turnrefs: node")
	if promptFallbackWhy("refs", ans) != "" {
		t.Fatal("bare fallback")
	}
	if got := promptKind("refs not answered in Go"); got != "prompt refs not answered in Go" {
		t.Fatalf("bare: %q", got)
	}
}
