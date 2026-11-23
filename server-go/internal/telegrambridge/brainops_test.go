package telegrambridge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestRecordFatigueAt(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a", "fatigue.json")
	at := time.Date(2026, 11, 23, 12, 0, 0, 0, time.Local)
	if !recordFatigueAt(p, at) {
		t.Fatal("no file: Go's")
	}
	b, _ := os.ReadFile(p)
	want := "{\n  \"fatigue\": 1.5,\n  \"messageCount\": 1,\n  \"lastMessageTime\": " + jsonx.FormatNumber(float64(at.UnixMilli())) +
		",\n  \"lastRestTime\": " + jsonx.FormatNumber(float64(at.UnixMilli())) + ",\n  \"manualSleep\": false,\n  \"manualWake\": false\n}"
	if string(b) != want {
		t.Fatalf("first:\n%s\nwant\n%s", b, want)
	}
	// Ten minutes later: 8 recovered, floor 0, +1.5.
	if !recordFatigueAt(p, at.Add(10*time.Minute)) {
		t.Fatal("second")
	}
	v, _ := jsonx.Parse(mustRead(t, p))
	o, _ := jsonx.AsObject(v)
	if o.Val("fatigue") != 1.5 || o.Val("messageCount") != 2.0 {
		t.Fatalf("second: %s", mustRead(t, p))
	}
	// Asleep since 3 h ago, daytime: auto-wake (-40), then the message.
	rest := float64(at.Add(-3 * time.Hour).UnixMilli())
	os.WriteFile(p, []byte(`{"fatigue":80,"messageCount":5,"lastMessageTime":`+jsonx.FormatNumber(float64(at.UnixMilli()))+`,"lastRestTime":`+jsonx.FormatNumber(rest)+`,"manualSleep":true,"manualWake":false}`), 0o644)
	if !recordFatigueAt(p, at) {
		t.Fatal("wake")
	}
	v, _ = jsonx.Parse(mustRead(t, p))
	o, _ = jsonx.AsObject(v)
	if o.Val("fatigue") != 41.5 || o.Val("manualSleep") != false || o.Val("messageCount") != 6.0 {
		t.Fatalf("wake: %s", mustRead(t, p))
	}
	// Invalid JSON: loadState's defaults.
	os.WriteFile(p, []byte(`{nope`), 0o644)
	if !recordFatigueAt(p, at) || !strings.Contains(string(mustRead(t, p)), `"messageCount": 1`) {
		t.Fatalf("bad json: %s", mustRead(t, p))
	}
	// What Node reads differently is Node's, untouched.
	for _, s := range []string{`[1]`, `{"fatigue":"1","messageCount":1,"lastMessageTime":1}`, `{"fatigue":1,"messageCount":1,"lastMessageTime":1,"x":"` + "\\u00e9" + `"}`, `{"fatigue":1,"messageCount":1,"lastMessageTime":1,"manualSleep":1}`} {
		os.WriteFile(p, []byte(s), 0o644)
		if recordFatigueAt(p, at) || string(mustRead(t, p)) != s {
			t.Fatalf("%s: not deferred", s)
		}
	}
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestCut16(t *testing.T) {
	if s, ok := cut16("abc", 300); !ok || s != "abc" {
		t.Fatal(s)
	}
	if s, ok := cut16("ab😀", 3); ok {
		t.Fatalf("split pair: %q", s)
	}
	if s, ok := cut16("ab😀c", 4); !ok || s != "ab😀" {
		t.Fatalf("%q", s)
	}
	if s, ok := cut16("a😀", 1); !ok || s != "a" {
		t.Fatalf("%q", s)
	}
}

// TestCommitmentPromptSpaces: Node's prompt has two spaces after the
// look-something-up example; an editor stripping them changed the request.
func TestCommitmentPromptSpaces(t *testing.T) {
	if !strings.Contains(commitmentPrompt, "(promised to look something up)  \n") {
		t.Fatal("commitmentPrompt lost the two trailing spaces of Node's prompt")
	}
	if strings.Count(commitmentPrompt, "%s") != 1 {
		t.Fatal("commitmentPrompt must have one excerpt placeholder")
	}
}
