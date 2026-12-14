package herdr

import "testing"

func TestColonSGRAndAPCStripping(t *testing.T) {
	raw := "\x1b_Ga=d;\x1b\\\x1b[38:2::225:100:50;48:2::20:20:20;4:3mhello\x1b[4:0m\x1b[38:5:196m!\x1b[0m"
	if got := StripAnsi(raw); got != "hello!" {
		t.Fatalf("StripAnsi = %q, want hello!", got)
	}
	if got := PromptStripAnsi(raw); got != "hello!" {
		t.Fatalf("PromptStripAnsi = %q, want hello!", got)
	}
	spans := ParseAnsi(raw)
	if len(spans) != 2 {
		t.Fatalf("spans = %+v", spans)
	}
	wantFg := Color{Kind: ColorRGB, R: 225, G: 100, B: 50}
	wantBg := Color{Kind: ColorRGB, R: 20, G: 20, B: 20}
	if spans[0].Style.Fg != wantFg || spans[0].Style.Bg != wantBg || !spans[0].Style.Underline {
		t.Fatalf("span[0] style = %+v", spans[0].Style)
	}
	if spans[1].Style.Underline || spans[1].Style.Fg != indexed(196) {
		t.Fatalf("span[1] style = %+v", spans[1].Style)
	}
}

func TestParsePromptGrokTrustHotkey(t *testing.T) {
	screen := "" +
		"Do you trust the contents of this directory?\n" +
		"/private/var/folders/tmp/proj\n" +
		"Grok Build may run or modify contents in this directory,\n" +
		"                 posing security risks.\n" +
		"\n" +
		"             Yes, proceed                 y\n" +
		"             No, quit                     n\n"
	p := ParsePrompt(screen)
	if p == nil {
		t.Fatal("expected Grok trust prompt to parse")
	}
	if p.Question == nil || *p.Question != "Do you trust the contents of this directory?" {
		t.Fatalf("question = %v", p.Question)
	}
	if len(p.Options) != 2 || p.Options[0].Label != "Yes, proceed" || p.Options[1].Label != "No, quit" {
		t.Fatalf("options = %+v", p.Options)
	}
	if keys := p.OptionKeys("1"); len(keys) != 1 || len(keys[0]) != 1 || keys[0][0] != "y" {
		t.Fatalf("option 1 keys = %+v", keys)
	}
	if keys := p.OptionKeys("2"); len(keys) != 1 || len(keys[0]) != 1 || keys[0][0] != "n" {
		t.Fatalf("option 2 keys = %+v", keys)
	}
	if p.Context == nil || len(p.Context.Detail) == 0 || p.Context.Detail[0] != "/private/var/folders/tmp/proj" {
		t.Fatalf("context = %+v", p.Context)
	}
}

func TestParsePromptGrokDoesNotMatchAboveInputBox(t *testing.T) {
	screen := "" +
		"Do you trust the contents of this directory?\n" +
		"             Yes, proceed                 y\n" +
		"             No, quit                     n\n" +
		"────────────────────────────────────────────\n" +
		"> \n" +
		"────────────────────────────────────────────\n"
	if p := ParsePrompt(screen); p != nil {
		t.Fatalf("expected nil above input box, got %+v", p)
	}
}
