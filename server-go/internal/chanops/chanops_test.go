package chanops

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestChatLogLine(t *testing.T) {
	at := time.Date(2026, 11, 24, 23, 5, 9, 0, time.FixedZone("x", 8*3600))
	file, line := ChatLogLine("/g", "discord", "700", "Uma", "a\nb", false, "", at, "m1")
	if file != filepath.Join("/g", "discord_700_2026-11-24.log") || line != "[15:05:09] [msg:m1] [Uma]: a b\n" {
		t.Fatalf("%q %q", file, line)
	}
	_, line = ChatLogLine("/g", "feishu", "oc", "Alma", "hi", true, "[Alma]", at, "")
	if line != "[15:05:09] [Alma]: hi\n" {
		t.Fatalf("%q", line)
	}
}

func TestSelfieAsk(t *testing.T) {
	for _, tc := range []struct {
		text      string
		stripFrom bool
		want      bool
	}{
		{"NSFW 自拍 please", false, true},
		{"a Selfie, nsfw", false, true},
		{"nsfw\nselfie", false, false}, // . stops at a line break
		{"[msg:nsfw] selfie", false, false},
		{"[From:nsfw] selfie", false, true},
		{"[From:nsfw] selfie", true, false},
		{"ſelfie nsfw", false, false}, // JS's non-unicode /i: ſ is not s
		{"hello", false, false},
	} {
		if got := SelfieAsk(tc.text, tc.stripFrom); got != tc.want {
			t.Errorf("%q %v: %v", tc.text, tc.stripFrom, got)
		}
	}
}

func TestCut16(t *testing.T) {
	if s, ok := Cut16("ab😀", 3); ok || s != "" {
		t.Fatalf("split pair: %q %v", s, ok)
	}
	if s, ok := Cut16("ab😀c", 4); !ok || s != "ab😀" {
		t.Fatalf("%q %v", s, ok)
	}
}

func TestFilesInParts(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	f := filepath.Join(home, "out.png")
	os.WriteFile(f, []byte("x"), 0o644)
	sent := filepath.Join(home, "sent.txt")
	os.WriteFile(sent, []byte("x"), 0o644)
	os.MkdirAll(filepath.Join(home, "dir.d"), 0o755)
	parse := func(s string) []any {
		v, err := jsonx.Parse([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return v.([]any)
	}
	got, err := filesInParts(parse(`[{"type":"text","text":"~/out.png"},{"type":"tool-Bash","result":"wrote ~/out.png. and ~/sent.txt, ~/dir.d /no/such.csv"}]`), map[string]bool{sent: true})
	if err != nil || len(got) != 1 || got[0] != f {
		t.Fatalf("%v %v", got, err)
	}
	if _, err := filesInParts(parse(`[{"type":"tool-Bash","text":{"x":1}}]`), nil); err != ErrNode {
		t.Fatalf("non-string text: %v", err)
	}
	got, err = filesInParts(parse(`[{"type":"tool-Bash","result":"nothing here"},{"type":"tool-Read","result":""}]`), nil)
	if err != nil || len(got) != 0 {
		t.Fatalf("%v %v", got, err)
	}
}

func TestAssistantMessageSkipsSubagentRows(t *testing.T) {
	const msgSchema = `CREATE TABLE chat_messages (id TEXT PRIMARY KEY NOT NULL, thread_id TEXT NOT NULL, parent_id TEXT, slot_id TEXT,
 depth INTEGER NOT NULL DEFAULT 0, parent_tool_call_id TEXT, message TEXT NOT NULL, timestamp TEXT NOT NULL, metadata TEXT DEFAULT '{}',
 created_at TEXT NOT NULL, updated_at TEXT NOT NULL);`
	db := routetest.DB(t, msgSchema)
	add := func(id, role, text, ts, ptc string) {
		t.Helper()
		msg := `{"id":"` + id + `","role":"` + role + `","parts":[{"type":"text","text":"` + text + `"}]}`
		var p any
		if ptc != "" {
			p = ptc
		}
		if _, err := db.Exec(`INSERT INTO chat_messages (id, thread_id, parent_tool_call_id, message, timestamp, created_at, updated_at) VALUES (?, 't1', ?, ?, ?, ?, ?)`, id, p, msg, ts, ts, ts); err != nil {
			t.Fatal(err)
		}
	}
	add("a1", "assistant", "First main", "2026-12-12T01:00:00.000Z", "")
	add("a2", "assistant", "Second main", "2026-12-12T01:01:00.000Z", "")
	add("sub1", "assistant", "Subagent", "2026-12-12T01:05:00.000Z", "tc_1")

	ctx := context.Background()
	last, err := LastAssistant(ctx, db, "t1")
	if err != nil || last == nil || last.Val("id") != "a2" {
		t.Fatalf("LastAssistant: %v %v", last, err)
	}
	byID, err := AssistantMessage(ctx, db, "t1", "a1")
	if err != nil || byID == nil || byID.Val("id") != "a1" {
		t.Fatalf("AssistantMessage(a1): %v %v", byID, err)
	}
	subID, err := AssistantMessage(ctx, db, "t1", "sub1")
	if err != nil || subID == nil || subID.Val("id") != "a2" {
		t.Fatalf("AssistantMessage(sub1) should skip subagent row: %v %v", subID, err)
	}
}
