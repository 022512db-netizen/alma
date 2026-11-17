package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

func TestCtContextTrim(t *testing.T) {
	for _, tc := range []struct{ name, before, after, pre, suf string }{
		{"short", "Run ", " now.", "Run", "now."},
		{"none", "", "", "", ""},
		// Cut inside a word: the context starts at the next word, ends at the last whole one.
		{"words",
			"The quick brown fox jumps over the lazy dog and keeps running ",
			" because the farmer opened the gate wide this morning",
			"…over the lazy dog and keeps running ", " because the farmer opened the gate wide…"},
		// Newlines and runs of spaces read as one space.
		{"space", "one\n\ntwo   ", "\tthree", "one two", "three"},
		// CJK breaks anywhere: exactly the window.
		{"cjk", strings.Repeat("险", 10) + strings.Repeat("令", 40), "", "…" + strings.Repeat("令", 40), ""},
	} {
		pre, suf := ctContext([]ui.SelectedText{{Text: tc.before + "SEL" + tc.after, Start: len([]rune(tc.before)), End: len([]rune(tc.before)) + 3}})
		if tc.name == "short" || tc.name == "space" {
			// The space next to the passage stays: it separates words.
			pre, suf = strings.TrimSpace(pre), strings.TrimSpace(suf)
		}
		if pre != tc.pre || suf != tc.suf {
			t.Errorf("%s: got %q / %q, want %q / %q", tc.name, pre, suf, tc.pre, tc.suf)
		}
	}
	// A selection over two paragraphs: context from the first's head and the last's tail.
	pre, suf := ctContext([]ui.SelectedText{{Text: "Alpha beta gamma", Start: 6, End: 16}, {Text: "delta epsilon", Start: 0, End: 5}})
	if pre != "Alpha " || suf != " epsilon" {
		t.Fatalf("multi: %q / %q", pre, suf)
	}
	// Every kept prefix is at most the window plus its ellipsis.
	long := strings.Repeat("a", 200) + " "
	if p := ctPrefix(long, ctContextRunes); len([]rune(p)) > ctContextRunes+1 || !strings.HasPrefix(p, "…a") {
		t.Fatalf("one long word: %q", p)
	}
	if p := ctSuffix(" "+long, ctContextRunes); !strings.HasSuffix(p, "a…") {
		t.Fatalf("one long word after: %q", p)
	}
}

// A passage that shows more than once in its paragraph takes its context
// from the occurrence that was selected (the selection's range), not the
// first, and the jump's mark lands on that occurrence again.
func TestCtCiteRepeatedPassage(t *testing.T) {
	para := "ship it. Then test, and ship it again."
	start := len([]rune("ship it. Then test, and "))
	pre, suf := ctContext([]ui.SelectedText{{Text: para, Start: start, End: start + len([]rune("ship it"))}})
	if pre != "ship it. Then test, and " || suf != " again." {
		t.Fatalf("second occurrence: %q / %q", pre, suf)
	}
	ct := &msgCite{MessageID: "a0", Text: "ship it", Prefix: pre, Suffix: suf}
	hs := ctMarkRanges(para, ctMarkLines(ct), strings.TrimPrefix(ct.Prefix, "…"), ui.RGBA(0, 0, 0, 1))
	if len(hs) != 1 || hs[0].Start != start || hs[0].End != start+7 {
		t.Fatalf("mark on the selected occurrence: %+v", hs)
	}
	// The first occurrence selected: no context before, the mark at 0.
	pre, _ = ctContext([]ui.SelectedText{{Text: para, Start: 0, End: 7}})
	if pre != "" {
		t.Fatalf("first occurrence: %q", pre)
	}
	if hs := ctMarkRanges(para, []string{"ship it"}, pre, ui.RGBA(0, 0, 0, 1)); len(hs) != 1 || hs[0].Start != 0 {
		t.Fatalf("mark on the first: %+v", hs)
	}
}

func TestCtMarkRanges(t *testing.T) {
	bg := ui.RGBA(0, 0, 0, 1)
	text := "Run it. Then run it again to be sure."
	hs := ctMarkRanges(text, []string{"run it"}, "Then ", bg)
	if len(hs) != 1 || hs[0].Start != 13 || hs[0].End != 19 {
		t.Fatalf("context picks the second: %+v", hs)
	}
	if hs := ctMarkRanges("部署部署完成", []string{"完成"}, "", bg); len(hs) != 1 || hs[0].Start != 4 {
		t.Fatalf("runes: %+v", hs)
	}
	if ctMarkRanges("nothing here", []string{"absent"}, "", bg) != nil {
		t.Fatal("marked text that is not there")
	}
}

const ctSrcText = "Moving them is safe. Want me to run it now? It's one command: `robocopy C:\\Windows\\Installer D:\\installer-msp-backup *.msp /MOV` (only the .msp files move; the .msi files and $PatchCache$ stay put)."
const ctSel = "robocopy C:\\Windows\\Installer D:\\installer-msp-backup *.msp /MOV"

// ctSceneCite is the cite a Quote of ctSel in a0 makes, as the pill builds it.
func ctSceneCite(ts *threadState) *n3aReplyTo {
	para := strings.ReplaceAll(ctSrcText, "`", "")
	start := strings.Index(para, ctSel)
	rs := len([]rune(para[:start]))
	return ctBuild(ts, "a0", ctSel, []ui.SelectedText{{Text: para, Start: rs, End: rs + len([]rune(ctSel))}})
}

func ctWithMeta(m api.Message, kv map[string]any) api.Message {
	m.Metadata.Extra = map[string]json.RawMessage{}
	for k, v := range kv {
		b, _ := json.Marshal(v)
		m.Metadata.Extra[k] = b
	}
	return m
}

// ctScene is a thread whose last turn quotes the answer before it; with
// cite false, the turn carries only its replyTo (an older client's send,
// or what an older client reads of a cite).
func ctScene(cite bool) (*App, *threadState) {
	a, ts := liveApp()
	ts.data.Messages = []api.Message{
		mustMsg("u0", "user", "duowan is gone. Uninstall yy for me too.", 0),
		mustMsg("a0", "assistant", ctSrcText, 1),
	}
	rt := ctSceneCite(ts)
	meta := map[string]any{"replyTo": rt}
	if cite {
		meta["cite"] = rt.cite
	}
	ts.data.Messages = append(ts.data.Messages, ctWithMeta(mustMsg("u1", "user", "What is this exactly? Windows updates?", 2), meta))
	return a, ts
}

func ctFrames(tt *ui.Tester, n int) {
	for i := 0; i < n; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
}

func TestCtBubbleAndJump(t *testing.T) {
	prev := i18n.Language()
	i18n.SetLanguage("en")
	defer i18n.SetLanguage(prev)

	// An old-format turn (replyTo only) still shows its reply quote above the bubble.
	a, _ := ctScene(false)
	tt := ui.NewTester(a.View, 1200, 800)
	ctFrames(tt, 6)
	if !tt.HasText(ctSel) {
		t.Fatalf("old reply quote missing: %q", tt.Texts())
	}
	if err := tt.Click("Quote: " + ctSel); err == nil {
		t.Fatal("an old reply drew a cite card")
	}

	// With its cite: the card in the bubble, context and all; a click jumps to a0 and marks it.
	a, ts := ctScene(true)
	ct := ctUserCite(&ts.data.Messages[2])
	if ct == nil || ct.Prefix == "" || !strings.HasPrefix(ct.Prefix, "…") || !strings.HasSuffix(ct.Suffix, "…") {
		t.Fatalf("cite %+v", ct)
	}
	tt = ui.NewTester(a.View, 1200, 800)
	ctFrames(tt, 6)
	if !tt.HasText(ct.Prefix) {
		t.Fatalf("no context in the bubble: %q", tt.Texts())
	}
	if err := tt.Click("Quote: " + ctSel); err != nil {
		t.Fatalf("no cite card: %v; %q", err, tt.Texts())
	}
	f := a.n3aS().flash
	if f == nil || f.id != "a0" || f.cite == nil {
		t.Fatalf("click did not jump to the source: %+v", f)
	}
	ctFrames(tt, 12)
	if f.start.IsZero() {
		t.Fatal("the source's mark never started")
	}
	// The mark plays out and lets go well within two seconds.
	ctFrames(tt, 120)
	if a.n3aS().flash != nil {
		t.Fatal("the mark never ended")
	}

	// A cite whose source left the thread draws, without a jump.
	ts.data.Messages = ts.data.Messages[2:]
	ctFrames(tt, 4)
	if !tt.HasText(ct.Prefix) {
		t.Fatal("the card went with its source")
	}
	if err := tt.Click("Quote: " + ctSel); err == nil {
		t.Fatal("a cite without its source still offers the jump")
	}
}

func TestCtSendCarriesCite(t *testing.T) {
	a, ts := ctScene(false)
	rt := ctSceneCite(ts)
	s := a.n3aS()
	s.pending["t1"] = rt
	a.n3aReplyTake("t1")
	meta := map[string]any{}
	var opt api.Message
	a.n3aReplyAttach("t1", meta, &opt)
	if meta["cite"] != rt.cite || meta["replyTo"] != rt {
		t.Fatalf("meta %+v", meta)
	}
	b, _ := json.Marshal(meta["replyTo"])
	if strings.Contains(string(b), "prefix") || !strings.Contains(string(b), `"excerpt":"robocopy`) {
		t.Fatalf("replyTo must stay the shape every client knows, its excerpt the passage: %s", b)
	}
	opt.Message.Role = "user"
	if got := ctUserCite(&opt); got == nil || got.Text != ctSel {
		t.Fatalf("optimistic bubble cite %+v", got)
	}
	// An edit keeps the cite with the reply it made.
	rt2 := a.n3aReplyEdit("t1", &opt, &api.Message{Message: api.UIMessage{Role: "user"}})
	if rt2 == nil || rt2.cite == nil || rt2.cite.Text != ctSel {
		t.Fatalf("edit lost the cite: %+v", rt2)
	}
}
