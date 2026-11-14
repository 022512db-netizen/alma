package workspaces

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestB63StripQuotes(t *testing.T) {
	for in, want := range map[string]string{
		`"feat: x"`: "feat: x", `'a"`: "a", `"`: "", `""`: "", `a`: "a", `"a`: "a", `a'`: "a", ``: ``, `''x''`: "'x'",
	} {
		if got := stripQuotes(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestB63ParseResolution(t *testing.T) {
	for _, c := range []struct{ in, content, expl, conf string }{
		{"merged\n---EXPLANATION---\nok\nCONFIDENCE: HIGH", "merged", "ok", "high"},
		{" x \n---EXPLANATION---\n a confidence:\u00a0 Low tail \n", "x", "a  tail", "low"},
		{"x---EXPLANATION---CONFIDENCE: maybe CONFIDENCE:MEDIUMish", "x", "CONFIDENCE: maybe ish", "medium"},
		{"x\n---EXPLANATION---\nno level", "x", "no level", "medium"},
		{"  only content \n", "only content", "AI resolved the conflict", "medium"},
		{"CONFIDENCE: HIGH", "CONFIDENCE: HIGH", "AI resolved the conflict", "medium"},
	} {
		o := parseResolution("f", c.in)
		if o.Val("resolvedContent") != c.content || o.Val("explanation") != c.expl || o.Val("confidence") != c.conf || o.Val("filePath") != "f" {
			t.Errorf("%q: %v", c.in, string(mustJSON(o)))
		}
	}
	// \s in a JS regex takes a U+FEFF.
	if _, _, l, ok := matchConfidence("CONFIDENCE:\ufeffhigh"); !ok || l != "high" {
		t.Fatal("U+FEFF is whitespace")
	}
}

func mustJSON(o *jsonx.Object) []byte {
	return jsonx.Marshal(o)
}

func TestB63ConflictContext(t *testing.T) {
	c, ok := readConflictContext(nil, "")
	if !ok || c.info() != "\nContext:\n- Branch: unknown\n- Target: main\n\n\n" {
		t.Fatalf("%q", c.info())
	}
	ctx := jsonx.NewObject()
	ctx.Set("branchName", "ignored")
	ctx.Set("targetBranch", "dev")
	ctx.Set("prTitle", "T")
	ctx.Set("prDescription", false)
	c, ok = readConflictContext(ctx, "wt")
	if !ok || c.info() != "\nContext:\n- Branch: wt\n- Target: dev\n- PR Title: T\n\n" {
		t.Fatalf("%q", c.info())
	}
	if _, ok := readConflictContext("str", ""); !ok {
		t.Fatal("a string spreads to no keys")
	}
	ctx.Set("prTitle", 3.0)
	if _, ok := readConflictContext(ctx, ""); ok {
		t.Fatal("a number title is Node's")
	}
}

func TestB63ConflictPrompt(t *testing.T) {
	f := jsonx.NewObject()
	f.Set("path", "a.txt")
	f.Set("oursContent", "O")
	f.Set("theirsContent", strings.Repeat("t", 4001))
	f.Set("baseContent", "")
	f.Set("conflictMarkers", "M")
	c, _ := readConflictContext(nil, "")
	p, ok := conflictPrompt(f, c)
	want := "Resolve this merge conflict in file: a.txt\n\n" + c.info() +
		"\n\n=== OURS VERSION (current branch) ===\nO\n\n=== THEIRS VERSION (incoming changes) ===\n" + strings.Repeat("t", 4000) + "\n... (content truncated)" +
		"\n\n\n\n=== FILE WITH CONFLICT MARKERS ===\nM\n\nPlease resolve this conflict and output the complete resolved file content."
	if !ok || p != want {
		t.Fatalf("%q", p)
	}
	f.Set("oursContent", strings.Repeat("a", 3999)+"😀")
	if _, ok := conflictPrompt(f, c); ok {
		t.Fatal("a cut through a surrogate pair is Node's")
	}
}
