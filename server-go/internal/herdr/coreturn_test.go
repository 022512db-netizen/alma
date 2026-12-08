package herdr

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestCoreTurnGolden runs every case in testdata/coreturn-cases.json and
// compares each line to testdata/coreturn-golden.jsonl, which
// electron/herdr/coreturn.golden.test.ts writes from the TypeScript code
// (HERDR_GOLDEN_UPDATE=1).
func TestCoreTurnGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/coreturn-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonx.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	cases, _ := doc.([]any)
	goldenRaw, err := os.ReadFile("testdata/coreturn-golden.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	golden := strings.Split(strings.TrimSuffix(string(goldenRaw), "\n"), "\n")
	if len(golden) != len(cases) {
		t.Fatalf("golden has %d lines, cases %d", len(golden), len(cases))
	}
	for i, c := range cases {
		o, _ := jsonx.AsObject(c)
		name, _ := o.Val("name").(string)
		line := jsonx.NewObject()
		line.Set("name", name)
		line.Set("out", runCoreTurnCase(t, o))
		if got := jsonx.MarshalString(line); got != golden[i] {
			t.Errorf("%s:\n got %s\nwant %s", name, got, golden[i])
		}
	}
}

func turnOf(v any) *Turn {
	o := objOf(v)
	if o == nil {
		return nil
	}
	s, _ := o.Val("state").(string)
	return &Turn{State: s, ToolPending: o.Val("toolPending") == true}
}

func runCoreTurnCase(t *testing.T, c *jsonx.Object) any {
	str := func(k string) string { s, _ := c.Val(k).(string); return s }
	num := func(k string) float64 { f, _ := c.Val(k).(float64); return f }
	lines := strsOf(c.Val("lines"))
	if lines == nil {
		lines = []string{}
	}
	screen := str("screen")
	switch str("op") {
	case "claudeTurn":
		return ClaudeTurn(lines).JSON()
	case "codexTurn":
		return CodexTurn(lines).JSON()
	case "piTurn":
		return PiTurn(lines).JSON()
	case "agyTurn":
		return AgyTurn(lines).JSON()
	case "agyAsks":
		return AgyAsks(lines)
	case "piTurnRuns":
		return PiTurnRuns(turnOf(c.Val("turn")), num("writtenAt"), num("now"))
	case "transcriptBusy":
		return TranscriptBusy(turnOf(c.Val("turn")), num("writtenAt"), num("now"))
	case "tailLines":
		file := filepath.Join(t.TempDir(), "log.jsonl")
		if s, ok := c.Val("content").(string); ok {
			if err := os.WriteFile(file, []byte(s), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return strList(TailLines(file, int64(num("bytes"))))
	case "pickerOpen":
		return PickerOpen(screen)
	case "waitsOnPerson":
		return WaitsOnPerson(screen)
	case "showsChoice":
		return ShowsChoice(screen)
	case "claudeComposer":
		if s, ok := ClaudeComposer(screen); ok {
			return s
		}
		return nil
	case "composerHoldsPaste":
		return ComposerHoldsPaste(screen)
	case "blankHcNotes":
		return strList(BlankHcNotes(lines))
	case "underInputBox":
		return UnderInputBox(lines, int(num("h")))
	case "inputBoxBelow":
		return InputBoxBelow(lines, int(num("end")))
	}
	t.Fatalf("unknown op %s", str("op"))
	return nil
}
