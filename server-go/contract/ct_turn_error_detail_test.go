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

// go-bridge(turn error detail): a Go turn's API call error reaches Node with
// what the AI SDK's APICallError carries, so the retry shell's
// formatGenerationError writes the op row as in node mode: the request body
// (`requestBody:`) of a 4xx before the stream, and a RetryError's lastError
// formatted as an Error instead of dumped as JSON. The lines must match in
// node, go and go-proxy mode. ALMA_NODE_TURN_ERROR_DETAIL=1 (read by Go and
// Node) brings back the old rows, so that run skips the golden and checks
// the 400 rows carry no request body.
// contract/testdata/turn-error-detail.golden.txt is recorded in node mode:
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestCtTurnErrorDetail sh server-go/scripts/contract.sh node
//	CT_RUN=TestCtTurnErrorDetail sh server-go/scripts/contract.sh go
//
// formatGenerationError puts each error's stack in and slices the whole at
// 2000 chars, so a row is compared with its stack frames stripped and up to
// a short prefix of its request body (a RetryError's: up to its lastError's
// first lines): past that, where the slice falls depends on the stacks. That
// the lastError carries its request body too is TestToTurnErrorRequestBody's.
var (
	turnDetailHost = regexp.MustCompile(`http://127\.0\.0\.1:\d+`)
	turnDetailDate = regexp.MustCompile(`"date": ?"[^"]*"`)
	// The system prompt names the host's OS ("You run on the owner's macOS
	// computer"): the request body's prefix would differ between machines.
	turnDetailOS = regexp.MustCompile(`('s) (?:macOS|Linux|Windows) (comput)`)
)

const turnDetailBodyPrefix = 160

func turnDetailRow(s string) string {
	s = turnCutStack.ReplaceAllString(s, "")
	s = turnDetailDate.ReplaceAllString(turnDetailHost.ReplaceAllString(s, "HOST"), `"date":<date>`)
	s = turnDetailOS.ReplaceAllString(s, "$1 <os> $2")
	if i := strings.Index(s, "\nlastError: "); i >= 0 {
		// A RetryError's own stack and its lastError's fill node mode's 2000
		// chars right after lastError's first lines (toString, then the
		// stack's message line): compare up to there. Before this piece Go's
		// lastError came out as its JSON (`lastError: {`).
		rest := s[i+1:]
		if parts := strings.SplitN(rest, "\n", 3); len(parts) == 3 {
			return s[:i+1] + parts[0] + "\n" + parts[1]
		}
		return s
	}
	if i := strings.Index(s, "requestBody: "); i >= 0 {
		end := i + len("requestBody: ") + turnDetailBodyPrefix
		if end < len(s) {
			s = s[:end] + "…"
		}
	}
	return s
}

func TestCtTurnErrorDetail(t *testing.T) {
	db := ctDB(t)
	c := newClient(t)
	llm := ctLLM(t)
	ws := wsDial(t, "/ws/threads")
	killed := os.Getenv("ALMA_NODE_TURN_ERROR_DETAIL") == "1" && b24Turns()
	var lines []string
	cases := []struct {
		label  string
		format string
		status int
	}{
		{"chat 400", "openai-chat", 400},
		{"responses 400", "openai-responses", 400},
		{"chat 500", "openai-chat", 500},
	}
	for _, tc := range cases {
		model := b5Provider(t, c, llm, "custom", map[string]any{"apiFormat": tc.format}, nil)
		provider, _, _ := strings.Cut(model, ":")
		tag := uniq("ct-detail")
		llm.On(tfStream(tag), mockllm.Reply{Status: tc.status, ErrorMessage: "ct-detail refused"})
		tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
		evs := turnEvents(t, ws, generate(t, ws, tid, model, tag), tid)
		norm := func(s string) string {
			s = strings.ReplaceAll(s, tag, "TAG")
			s = strings.ReplaceAll(s, tid, "<thread>")
			return strings.ReplaceAll(s, provider, "<provider>")
		}
		if i := indexOf(evs, 0, isType("generation_error")); i >= 0 {
			b, _ := json.Marshal(evs[i]["data"])
			lines = append(lines, fmt.Sprintf("%s: generation_error %s", tc.label, norm(turnCutStack.ReplaceAllString(string(b), ""))))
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
			t.Logf("%s op row (stack stripped): %s", tc.label, norm(turnCutStack.ReplaceAllString(msg.String, "")))
			row := fmt.Sprintf("status=%s error_name=%s error_message=%q", status, ns(name), turnDetailRow(ns(msg)))
			if seen[row] == 0 {
				order = append(order, row)
			}
			seen[row]++
			n++
		}
		rows.Close()
		for _, row := range order {
			lines = append(lines, fmt.Sprintf("%s ops x%d %s", tc.label, seen[row], row))
			if killed && tc.status == 400 && strings.Contains(row, "requestBody:") {
				t.Errorf("ALMA_NODE_TURN_ERROR_DETAIL=1: %s row still carries the request body: %s", tc.label, row)
			}
		}
		lines = append(lines, fmt.Sprintf("%s ops=%d", tc.label, n))
	}
	if killed {
		t.Logf("ALMA_NODE_TURN_ERROR_DETAIL=1: golden skipped; lines:\n%s", strings.Join(lines, "\n"))
		return
	}
	goldenCompare(t, "turn-error-detail.golden.txt", lines)
}
