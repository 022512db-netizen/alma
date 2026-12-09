//go:build !windows

package turns

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

func shellNodePost(t *testing.T, body string) map[string]any {
	t.Helper()
	rec := httptest.NewRecorder()
	ServeShellNode(rec, httptest.NewRequest(http.MethodPost, ShellNodePath, strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("%s: %d %s", body, rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// X: @JonahFu — a background task a Go turn started finished, its
// completion resumed the thread in a Node turn, and Node's BashOutput could
// not find the shell, so the model ran the task again. Node now reads the
// shell here: the finished task's output, once, with no second run.
func TestShellNodeReadsGoShellForNodeTurn(t *testing.T) {
	tr, b, root := newBashTestTurn(t)
	runs := filepath.Join(root, "runs")
	v, err := runNative(t, tr, "Bash", bashIn("command", "echo run >> "+runs+"; echo built", "description", "build", "run_in_background", true))
	if err != nil {
		t.Fatal(err)
	}
	id := v.(*jsjson.Object).GetString("bash_id")
	deadline := time.Now().Add(10 * time.Second)
	for len(b.opsOf("done")) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("no done")
		}
		time.Sleep(20 * time.Millisecond)
	}

	got := shellNodePost(t, `{"op":"output","id":"`+id+`","waitMs":30000}`)
	if got["found"] != true {
		t.Fatalf("%v", got)
	}
	sh := got["shell"].(map[string]any)
	if sh["id"] != id || sh["stdout"] != "built\n" || sh["running"] != false || sh["exitCode"] != float64(0) || sh["finishedAt"] == nil || sh["command"] == nil {
		t.Fatalf("%v", sh)
	}
	s := getBashShell(id)
	s.mu.Lock()
	read := s.readOut == s.outLen && s.readErr == s.errLen
	s.mu.Unlock()
	if !read {
		t.Fatal("read watermark not recorded")
	}
	if data, _ := os.ReadFile(runs); string(data) != "run\n" {
		t.Fatalf("the task ran %q", data)
	}

	if got := shellNodePost(t, `{"op":"output","id":"nope","waitMs":0}`); got["found"] != false {
		t.Fatalf("%v", got)
	}
}

func TestShellNodeWaitsAndKills(t *testing.T) {
	tr, _, _ := newBashTestTurn(t)
	v, err := runNative(t, tr, "Bash", bashIn("command", "echo up; sleep 30", "description", "srv", "run_in_background", true))
	if err != nil {
		t.Fatal(err)
	}
	id := v.(*jsjson.Object).GetString("bash_id")
	start := time.Now()
	got := shellNodePost(t, `{"op":"output","id":"`+id+`","waitMs":300}`)
	if sh := got["shell"].(map[string]any); sh["running"] != true || time.Since(start) < 250*time.Millisecond {
		t.Fatalf("%v after %v", got, time.Since(start))
	}
	k := shellNodePost(t, `{"op":"kill","id":"`+id+`"}`)
	if k["found"] != true || k["killed"] != true || k["signal"] != "SIGTERM" {
		t.Fatalf("%v", k)
	}
	got = shellNodePost(t, `{"op":"output","id":"`+id+`","waitMs":5000}`)
	if sh := got["shell"].(map[string]any); sh["running"] != false || sh["signal"] != "SIGTERM" {
		t.Fatalf("%v", got)
	}
	if k := shellNodePost(t, `{"op":"kill","id":"nope"}`); k["found"] != false {
		t.Fatalf("%v", k)
	}
}
