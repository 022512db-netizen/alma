//go:build contract

package contract

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(turn cut error): a Go turn whose response body is cut off
// mid-stream reports it the way undici does (`TypeError: terminated`, cause
// SocketError UND_ERR_SOCKET "other side closed"), captured as Node's
// readUIMessageStream captures it rather than through streamText's onError.
// So the retry shell retries it as a cut stream, the op rows carry no error,
// and generation_error reads as in node mode. The lines must match in node,
// go and go-proxy mode. ALMA_NODE_TURN_CUT_ERROR=1 brings back Go's own
// error (not retried), so the run skips the golden and checks only that Go
// mapped nothing.
// contract/testdata/turn-cut-error.golden.txt is recorded in node mode:
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestCtTurnCutError sh server-go/scripts/contract.sh node
//	CT_RUN=TestCtTurnCutError sh server-go/scripts/contract.sh go
//
// The server log proves Go mapped it: "transport cut (…) is undici's terminated".
func turnCutErrorInGo() bool {
	return b24Turns() && os.Getenv("ALMA_NODE_TURN_CUT_ERROR") != "1"
}

// turnCutStack is a JS stack frame line.
var turnCutStack = regexp.MustCompile(`\n +at [^\n]*`)

func TestCtTurnCutError(t *testing.T) {
	db := ctDB(t)
	c := newClient(t)
	llm := ctLLM(t)
	ws := wsDial(t, "/ws/threads")
	from := 0
	if b24HasLog(t) {
		from = len(b24Log(t))
	}
	var lines []string
	cases := []struct {
		label  string
		typ    string
		format string
	}{
		{"chat cut", "custom", "openai-chat"},
		{"responses cut", "custom", "openai-responses"},
	}
	for _, tc := range cases {
		var extra map[string]any
		if tc.format != "" {
			extra = map[string]any{"apiFormat": tc.format}
		}
		model := b5Provider(t, c, llm, tc.typ, extra, nil)
		provider, _, _ := strings.Cut(model, ":")
		tag := uniq("ct-cut")
		llm.On(tfStream(tag), mockllm.Reply{Text: "ct-cut half way", Cut: true})
		tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
		evs := turnEvents(t, ws, generate(t, ws, tid, model, tag), tid)
		norm := func(s string) string {
			s = turnCutStack.ReplaceAllString(s, "")
			s = strings.ReplaceAll(s, tag, "TAG")
			s = strings.ReplaceAll(s, tid, "<thread>")
			return strings.ReplaceAll(s, provider, "<provider>")
		}
		if i := indexOf(evs, 0, isType("generation_error")); i >= 0 {
			b, _ := json.Marshal(evs[i]["data"])
			lines = append(lines, fmt.Sprintf("%s: generation_error %s", tc.label, norm(string(b))))
		} else {
			lines = append(lines, fmt.Sprintf("%s: no generation_error", tc.label))
		}
		eventually(t, 30*time.Second, tc.label+" ops final", func() bool {
			var n int
			return db.QueryRow(`SELECT COUNT(*) FROM agent_op_traces WHERE thread_id = ? AND status = 'running'`, tid).Scan(&n) == nil && n == 0
		})
		rows, err := db.Query(`SELECT status, error_name, error_message FROM agent_op_traces WHERE thread_id = ? ORDER BY started_at, id`, tid)
		if err != nil {
			t.Fatal(err)
		}
		n, seen := 0, map[string]int{}
		var order []string
		for rows.Next() {
			var status string
			var name, msg sql.NullString
			if err := rows.Scan(&status, &name, &msg); err != nil {
				t.Fatal(err)
			}
			ns := func(v sql.NullString) string {
				if !v.Valid {
					return "null"
				}
				return norm(v.String)
			}
			row := "status=" + status + " error_name=" + ns(name) + " error_message=" + ns(msg)
			if seen[row] == 0 {
				order = append(order, row)
			}
			seen[row]++
			n++
		}
		rows.Close()
		for _, row := range order {
			lines = append(lines, fmt.Sprintf("%s ops x%d %s", tc.label, seen[row], row))
		}
		lines = append(lines, fmt.Sprintf("%s ops=%d", tc.label, n))
	}
	if os.Getenv("ALMA_NODE_TURN_CUT_ERROR") == "1" && b24Turns() {
		// The switch brings back Go's own error, which node mode never shows
		// (not retried; generation_error carries a stack): the golden is
		// node's, so only the log check below applies.
		t.Logf("ALMA_NODE_TURN_CUT_ERROR=1: golden skipped; lines:\n%s", strings.Join(lines, "\n"))
	} else {
		goldenCompare(t, "turn-cut-error.golden.txt", lines)
	}

	if !b24HasLog(t) {
		return
	}
	got := strings.Count(b24Log(t)[from:], "is undici's terminated")
	t.Logf("%d transport cuts mapped in Go", got)
	if turnCutErrorInGo() && got < len(cases) {
		t.Errorf("%d transport cuts mapped in Go, want at least %d (mode %s)", got, len(cases), ctServer())
	}
	if !turnCutErrorInGo() && got != 0 {
		t.Errorf("%d transport cuts mapped in Go (mode %s, ALMA_NODE_TURN_CUT_ERROR=%q)", got, ctServer(), os.Getenv("ALMA_NODE_TURN_CUT_ERROR"))
	}
}
