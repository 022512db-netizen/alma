package herdrtranscript

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A pi chat that quotes \ud83d as text (an escaped backslash in its JSON) is
// read, not handed to Node: with herdr on Go that hand-off was a 404 and the
// phone showed "The computer answered with HTTP 404" (Discord: Zhu_Low_Key).
func TestQuotedSurrogateEscapeIsText(t *testing.T) {
	if loneSurrogate(`{"t":"half of an emoji as a lone \\ud83d here"}`) {
		t.Fatal(`\\ud83d taken for a surrogate`)
	}
	if !loneSurrogate(`{"t":"\ud83d alone"}`) || !loneSurrogate(`{"t":"\\\ud83d"}`) {
		t.Fatal("a real lone surrogate missed")
	}
	if loneSurrogate(`{"t":"😀"}`) {
		t.Fatal("a pair taken for a lone surrogate")
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "s.jsonl")
	body := `{"type":"session","id":"s1","cwd":"/w"}` + "\n" +
		`{"type":"message","id":"m1","message":{"role":"user","content":[{"type":"text","text":"why is \\ud83d a lone surrogate?"}]}}` + "\n" +
		`{"type":"message","id":"m2","message":{"role":"assistant","content":[{"type":"text","text":"It is half of an emoji."}]}}` + "\n"
	if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	tr := &Transcript{Path: file, Format: Pi, Images: NewImageStore(filepath.Join(dir, "img"))}
	page, err := tr.ReadBefore(-1, 60)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 || !strings.Contains(page.Items[0].Text, `\ud83d`) {
		t.Fatalf("items %d, first %q", len(page.Items), page.Items[0].Text)
	}
}

// A real lone surrogate is unsure for Node, or U+FFFD when herdr is Go's.
func TestLoneSurrogateWithHerdrOnGo(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "s.jsonl")
	body := `{"type":"message","id":"m1","message":{"role":"user","content":[{"type":"text","text":"cut \ud83d"}]}}` + "\n"
	if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	tr := &Transcript{Path: file, Format: Pi, Images: NewImageStore(filepath.Join(dir, "img"))}
	if _, err := tr.ReadBefore(-1, 60); err != ErrUnsure {
		t.Fatalf("node fallback: err %v", err)
	}
	SetReplaceLoneSurrogates(true)
	defer SetReplaceLoneSurrogates(false)
	page, err := tr.ReadBefore(-1, 60)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].Text != "cut �" {
		t.Fatalf("items %+v", page.Items)
	}
}
