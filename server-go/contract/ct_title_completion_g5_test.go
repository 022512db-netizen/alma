//go:build contract

package contract

import (
	"bytes"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// G5a: finalizeTurn's completion-pass title (scheduleThreadTitleGeneration
// with the thread's rows) — Node's call, handed to Go's title code, in node
// mode and with the kill switch; Go's own schedule from the stored rows
// after the finish for a Go turn (server-go/internal/turns/title.go). The
// user-message pass fails (no fallback there), the model's reply waits for
// it, and the completion pass names the thread from the whole turn. The
// golden keeps the title broadcasts, the stored title and every title
// request's prompt.

// g5aTitleInGo: a Go turn schedules its completion-pass title itself.
func g5aTitleInGo() bool {
	return b24Turns() && os.Getenv("ALMA_GO_ROUTES") != "off" && os.Getenv("ALMA_NODE_TITLE") != "1" &&
		os.Getenv("ALMA_NODE_GEN_FINALIZE") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}

func TestCtTitleCompletionG5(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	model := b5Provider(t, c, llm, "openai", nil, nil)
	mcToolModel(t, c, model)
	ws := wsDial(t, "/ws/threads")

	tag := uniq("ct-g5t")
	norm := func(s string) string { return strings.ReplaceAll(s, tag, "TAG") }
	tid := str(ctThread(t, c, map[string]any{"model": model, "title": "New Chat"})["id"])
	normID := func(s string) string { return strings.ReplaceAll(norm(s), tid, "TID") }

	// The user-message pass: no title, and no fallback from it.
	llm.Once(isTitleReq(tag), mockllm.Reply{Status: 400, ErrorMessage: "not yet"})
	llm.On(isTitleReq(tag), mockllm.Reply{Text: `"Done ` + tag + `"`})
	// The reply waits for the user-message pass to end (its
	// title_generating false), so the completion pass never meets it.
	gate := make(chan struct{})
	mark := ws.mark()
	go func() {
		defer close(gate)
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		deadline := time.After(30 * time.Second)
		for {
			for _, m := range ws.since(mark) {
				if m["type"] == "title_generating" && dig(m, "data", "id") == tid && dig(m, "data", "isGeneratingTitle") == false {
					return
				}
			}
			select {
			case <-tick.C:
			case <-deadline:
				return
			}
		}
	}()
	llm.On(func(r *mockllm.Request) bool {
		return bytes.Contains(r.Body, []byte(tag)) && !isTitleReq(tag)(r) && !bytes.Contains(r.Body, []byte("You name folders."))
	}, mockllm.Reply{Text: "Reply " + tag, Gate: gate})

	from := b25LogLen(t)
	titleTurn(t, c, ws, model, tid, "plan the trip for "+tag)
	ws.waitFor(mark, 30*time.Second, "title_generated", func(m map[string]any) bool {
		return m["type"] == "title_generated" && dig(m, "data", "id") == tid
	})

	var lines []string
	for _, e := range titleEvents(ws, mark, tid) {
		lines = append(lines, "event: "+normID(e))
	}
	lines = append(lines, "title: "+norm(str(c.get("/api/threads/"+esc(tid)).Want(200).Obj()["title"])))
	reqs := titleReqs(llm, tag)
	lines = append(lines, "title requests: "+itoa(len(reqs)))
	for _, r := range reqs {
		strs := map[string]bool{}
		jsonStrings(r.JSON, strs)
		var prompts []string
		for s := range strs {
			if strings.HasPrefix(s, "Generate a concise title") {
				prompts = append(prompts, s)
			}
		}
		sort.Strings(prompts)
		for _, p := range prompts {
			lines = append(lines, "prompt: "+strings.ReplaceAll(normID(p), "\n", `\n`))
		}
		lines = append(lines, "x-session-id: "+normID(r.Header.Get("X-Session-Id")))
	}
	if b24HasLog(t) {
		want := 0
		if g5aTitleInGo() {
			want = 1
		}
		needle := "[turn-finish] thread " + tid + ": title scheduled in Go"
		if want == 1 {
			eventually(t, 10*time.Second, needle, func() bool { return b27Count(t, from, needle) >= 1 })
		}
		if k := b27Count(t, from, needle); k != want {
			t.Errorf("%d completion-pass title(s) scheduled in Go, want %d", k, want)
		}
		if k := b27Count(t, from, "[TitleGen] thread "+tid+": completion pass to Node"); k != 0 {
			t.Errorf("%d completion pass(es) fell back to Node", k)
		}
	}
	goldenCompare(t, "title-completion-g5.golden.txt", lines)
}
