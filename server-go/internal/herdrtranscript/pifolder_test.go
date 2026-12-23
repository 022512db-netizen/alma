package herdrtranscript

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// A pi told to keep its sessions in another folder (`--session-dir`,
// PI_CODING_AGENT_DIR) is read from where it said its file is.
func TestFindPiTranscriptInAFolderOfTheUsersOwn(t *testing.T) {
	home, own := t.TempDir(), t.TempDir()
	file := filepath.Join(own, "2001-09-09T01-46-40-000Z_abc.jsonl")
	notes := filepath.Join(own, "notes.jsonl")
	for _, f := range []string{file, notes} {
		if err := os.WriteFile(f, []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	dir := PiSessionsDir(home)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for pid, r := range map[int][2]string{7: {"abc", file}, 8: {"other", notes}, 9: {"gone", filepath.Join(own, "x_gone.jsonl")}} {
		body := fmt.Sprintf(`{"v":1,"pid":%d,"sessionId":%q,"sessionFile":%q,"at":1}`, pid, r[0], r[1])
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%d.json", pid)), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for id, want := range map[string]string{"abc": file, "other": "", "gone": "", "none": ""} {
		if got := FindPiTranscript("id", id, home); got != want {
			t.Errorf("%s: %q, want %q", id, got, want)
		}
	}
}
