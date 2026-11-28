//go:build contract

package contract

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestCtActivityRetryFailedG24 is POST sessions/retry-failed
// (ActivityAnalyzer.retryFailed) on the native app's recorder, recorded in
// node mode and replayed on a fresh lazy server, where the analyzer is
// Go's (G24) and the route runs without Node:
//
//	CT_G24_RECORDER=1 CT_UPDATE_GOLDEN=1 CT_RUN='^TestCtActivityRetryFailedG24$' sh scripts/contract.sh node
//	CT_G24_RECORDER=1 ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtActivityRetryFailedG24$' sh scripts/contract.sh go
//
// Every failed session goes back to pending with a fresh retry budget; the
// pass the route starts analyzes the closed one (below threshold:
// skipped), the open one waits, and an analyzed one is left alone. A
// second call finds nothing to queue.
func TestCtActivityRetryFailedG24(t *testing.T) {
	ctl := os.Getenv("ALMA_CT_G24")
	if ctl == "" || runtime.GOOS != "darwin" {
		t.Skip("CT_G24_RECORDER=1 runs only, on macOS")
	}
	c := newClient(t)
	db := ctDB(t)
	logf := os.Getenv("ALMA_CT_SERVER_LOG")
	fresh := os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_SERVER") == "go" &&
		os.Getenv("ALMA_CT_LAZY_FRESH") == "1" && logf != ""
	var lines []string
	add := func(format string, a ...any) { lines = append(lines, fmt.Sprintf(format, a...)) }

	// The boot builds the store and starts the recorder.
	deadline := time.Now().Add(30 * time.Second)
	for c.get("/api/activity-recorder/status").Want(200).Obj()["running"] != true {
		if time.Now().After(deadline) {
			t.Fatal("the recorder did not start")
		}
		time.Sleep(100 * time.Millisecond)
	}
	// 2026-01-01, hours apart: nothing the recorder writes is near them,
	// and the pass merges none of them.
	const day = int64(1767225600000)
	ins := func(id string, start int64, ended any, status string) {
		t.Helper()
		if _, err := db.Exec(`INSERT INTO activity_sessions (id, started_at, ended_at, duration_ms, event_count, snapshot_count,
			analysis_status, analysis_error, analysis_attempts, analysis_retry_at, created_at, updated_at)
			VALUES (?, ?, ?, 1000, 1, 0, ?, 'model unreachable', 5, ?, ?, ?)`, id, start, ended, status, day+1, day, day); err != nil {
			t.Fatal(err)
		}
	}
	ins("ct-retry-closed", day, day+1000, "failed")
	ins("ct-retry-open", day+7_200_000, nil, "failed")
	ins("ct-retry-analyzed", day+14_400_000, day+14_401_000, "analyzed")
	before := time.Now().UnixMilli()

	// route: POST /api/activity-recorder/sessions/retry-failed
	add("retry-failed: %s", strings.TrimSpace(string(c.post("/api/activity-recorder/sessions/retry-failed", map[string]any{}).Want(200).Body)))
	row := func(id string) (string, int64) {
		var st string
		var desc, errMsg, retry, analyzed any
		var att, upd int64
		if err := db.QueryRow(`SELECT analysis_status, analysis_description, analysis_error, analysis_attempts, analysis_retry_at,
			analyzed_at, updated_at FROM activity_sessions WHERE id = ?`, id).Scan(&st, &desc, &errMsg, &att, &retry, &analyzed, &upd); err != nil {
			t.Fatal(err)
		}
		stamp := func(v any) string {
			switch n := v.(type) {
			case nil:
				return "null"
			case int64:
				if n >= before {
					return "now"
				}
				return fmt.Sprint(n - day)
			}
			return fmt.Sprintf("%T", v)
		}
		return fmt.Sprintf("status=%s description=%v error=%v attempts=%d retryAt=%s analyzedAt=%s updatedAt=%s",
			st, desc, errMsg, att, stamp(retry), stamp(analyzed), stamp(upd)), upd
	}
	deadline = time.Now().Add(20 * time.Second)
	for {
		if r, _ := row("ct-retry-closed"); strings.HasPrefix(r, "status=skipped") {
			break
		}
		if time.Now().After(deadline) {
			r, _ := row("ct-retry-closed")
			t.Fatalf("the pass did not analyze ct-retry-closed: %s", r)
		}
		time.Sleep(50 * time.Millisecond)
	}
	for _, id := range []string{"ct-retry-closed", "ct-retry-open", "ct-retry-analyzed"} {
		r, _ := row(id)
		add("%s: %s", id, r)
	}
	add("retry-failed again: %s", strings.TrimSpace(string(c.post("/api/activity-recorder/sessions/retry-failed", map[string]any{}).Want(200).Body)))
	got := strings.Join(lines, "\n") + "\n"
	golden := filepath.Join("testdata", "activity-retry-failed-g24.golden.txt")
	if os.Getenv("CT_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("golden:\n%s", got)
		return
	}
	want, _ := os.ReadFile(golden)
	if got != string(want) {
		t.Errorf("differs from %s; got:\n%s\nwant:\n%s", golden, got, want)
	}
	if fresh {
		g21NoNode(t, logf, "retry-failed")
		t.Logf("fresh: retry-failed and its pass ran without Node")
	}
}
