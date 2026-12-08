//go:build contract

package contract

import (
	"os"
	"strings"
	"testing"
	"time"
)

// G51, startup recovery: contract.sh's CT_G51_RECOVERY seed leaves two
// threads a quit cut off (one generating, one with an interrupted tool
// call); 10 s after the boot each gets the recovery turn — the user
// message Node writes, marked isRecoveryInjected, answered by the mock.
// On a fresh lazy server Go starts both and Node never starts; on an eager
// one Node's resume pass does, to the same rows. Run alone:
//
//	CT_G51_RECOVERY=1 ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtG51Recovery$' sh server-go/scripts/contract.sh go
//	CT_G51_RECOVERY=1 CT_RUN='^TestCtG51Recovery$' sh server-go/scripts/contract.sh go
func TestCtG51Recovery(t *testing.T) {
	logPath := os.Getenv("ALMA_CT_SERVER_LOG")
	if os.Getenv("CT_G51_RECOVERY") != "1" || os.Getenv("ALMA_CT_SERVER") != "go" || logPath == "" {
		t.Skip("needs contract.sh's CT_G51_RECOVERY=1 seed (go mode)")
	}
	lazy := os.Getenv("ALMA_GO_LAZY_NODE") == "1"
	if lazy && (os.Getenv("ALMA_CT_LAZY_FRESH") != "1" || os.Getenv("ALMA_NODE_RECOVERY") == "1" || os.Getenv("ALMA_GO_IDLE_TURN") == "0") {
		t.Skip("lazy: a fresh server with Go's recovery on")
	}
	serverLog := func() string {
		b, _ := os.ReadFile(logPath)
		return string(b)
	}
	if lazy {
		g21NoNode(t, logPath, "boot")
	}
	c := newClient(t)
	const head = "[System: The app was restarted while you were in the middle of a task. Your previous generation was interrupted.\n"
	const tail = "\nPlease review what you were doing and continue where you left off. Check the results of any interrupted tool calls — they may have partially completed. If the task is no longer relevant, just acknowledge the interruption.]"
	for _, tc := range []struct{ tid, first, ctx string }{
		{"ct-g51-gen", "ct-g51-g1", ""},
		{"ct-g51-tool", "ct-g51-t2", "Last message: ct-g51 working\nLast tools: bash: {\"command\":\"ls\"}\n"},
	} {
		eventually(t, 60*time.Second, tc.tid+" resumed", func() bool {
			if b24Generating(t, c, tc.tid) {
				return false
			}
			ids, rows := tfRows(t, c, tc.tid)
			return len(ids) >= 2 && ids[len(ids)-1] != tc.first && assistantText(rows[ids[len(ids)-1]]) == "ct-g51 resumed"
		})
		tfIdle(t, c, tc.tid)
		ids, rows := tfRows(t, c, tc.tid)
		if len(ids) < 3 || ids[len(ids)-3] != tc.first {
			t.Fatalf("%s rows %v", tc.tid, ids)
		}
		u := rows[ids[len(ids)-2]]
		md := dig(u, "metadata")
		if dig(u, "message", "role") != "user" || dig(md, "source") != "recovery" || dig(md, "automated") != true || dig(md, "isRecoveryInjected") != true {
			t.Fatalf("%s recovery row %v", tc.tid, u)
		}
		parts, _ := dig(u, "message", "parts").([]any)
		if len(parts) != 1 || dig(parts[0], "type") != "text" || dig(parts[0], "text") != head+tc.ctx+tail {
			t.Fatalf("%s recovery parts %v", tc.tid, parts)
		}
		want := "[StartupRecovery] Resuming interrupted task in thread: " + tc.tid + " (\"ct g51 "
		if !strings.Contains(serverLog(), want) {
			t.Fatalf("no %q in the log", want)
		}
		if n := strings.Count(serverLog(), "Resuming interrupted task in thread: "+tc.tid+" "); n != 1 {
			t.Fatalf("%s resumed %d times", tc.tid, n)
		}
	}
	l := serverLog()
	if lazy {
		if !strings.Contains(l, "with interrupted tasks to resume (Go, Node idle)") || strings.Count(l, ") from Go (claim ") != 2 {
			t.Fatal("not resumed from Go")
		}
		g21NoNode(t, logPath, "recovery")
	} else if strings.Contains(l, "from Go (claim ") {
		t.Fatal("Go resumed with Node up")
	}
	if _, err := os.Stat(os.Getenv("ALMA_CT_DATA") + "/.go-startup-reset.json"); !os.IsNotExist(err) {
		t.Fatalf("handoff file left: %v", err)
	}
}
