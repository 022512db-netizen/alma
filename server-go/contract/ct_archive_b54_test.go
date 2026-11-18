//go:build contract

package contract

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/archiver"
	"github.com/yetone/alma/server-go/internal/mockllm"
)

var b54Time = regexp.MustCompile(`\(\d{4}-\d{2}-\d{2} \d{2}:\d{2}\)`)

// b54Dir is the archiver's folder: settings workspace.path, else the
// default workspace under the data dir.
func b54Dir(t *testing.T, c *ctClient) string {
	t.Helper()
	if p, _ := dig(c.get("/api/settings").Want(200).Obj(), "workspace", "path").(string); p != "" {
		return filepath.Join(p, "threads")
	}
	data := os.Getenv("ALMA_CT_DATA")
	if data == "" {
		t.Skip("ALMA_CT_DATA unset: the archive folder is unknown")
	}
	return filepath.Join(data, "workspaces", "default", "threads")
}

// b54Find returns the archived file whose frontmatter names the thread.
func b54Find(dir, tid string) (string, string) {
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err == nil && strings.Contains(string(b), "\nthreadId: "+tid+"\n") {
			return e.Name(), string(b)
		}
	}
	return "", ""
}

// TestCtThreadArchiveB54 checks the thread archiver's markdown (B54): a
// full pass from POST /api/threads/archive over a seeded thread (an unsafe
// title, a [System: …] prefix, text parts joined, a row without text, a
// cron thread left out), then a real turn's end archiving its thread after
// the debounce. Node, Go, go-proxy and TURNS share one golden.
func TestCtThreadArchiveB54(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	llm := ctLLM(t)
	n := newB22Norm()
	_, model := ctProvider(t, c, llm, "custom")
	dir := b54Dir(t, c)
	var lines []string

	u := uniq("b54")
	n.add(u, "<u>")
	title := `ct ` + u + ` "q"/x  y`
	tid := str(ctThread(t, c, map[string]any{"title": title})["id"])
	n.add(tid, "<tid>")
	cron := str(ctThread(t, c, map[string]any{"title": "⏰ Cron: " + u})["id"])
	t.Cleanup(func() {
		ctExec(t, db, `DELETE FROM chat_messages WHERE id LIKE 'ct-b54-%'`)
		for _, id := range []string{tid, cron} {
			if f, _ := b54Find(dir, id); f != "" {
				os.Remove(filepath.Join(dir, f))
			}
		}
	})
	ctExec(t, db, `UPDATE chat_threads SET created_at = '2001-04-01T00:00:00.000Z', updated_at = '2001-04-02T00:00:00.000Z' WHERE id IN (?, ?)`, tid, cron)
	msg := func(id, thread, created, body string) {
		ctExec(t, db, `INSERT INTO chat_messages (id, thread_id, depth, message, timestamp, created_at, updated_at) VALUES (?, ?, 0, ?, ?, ?, ?)`,
			id, thread, body, created, created, created)
	}
	msg("ct-b54-1", tid, "2001-04-01T08:30:00.000Z", `{"id":"ct-b54-1","role":"user","parts":[{"type":"text","text":"[System: via telegram]\n  hello there "}]}`)
	msg("ct-b54-2", tid, "2001-04-01T08:31:00.000Z", `{"id":"ct-b54-2","role":"assistant","parts":[{"type":"reasoning","text":"hidden"},{"type":"text","text":"first"},{"type":"text","text":"  "},{"type":"text","text":"second"}]}`)
	msg("ct-b54-3", tid, "2001-04-01T08:32:00.000Z", `{"id":"ct-b54-3","role":"assistant","parts":[{"type":"tool-x","state":"output-available"}]}`)
	msg("ct-b54-4", cron, "2001-04-01T08:33:00.000Z", `{"id":"ct-b54-4","role":"user","parts":[{"type":"text","text":"cron"}]}`)
	for _, ts := range []string{"2001-04-01T08:30:00.000Z", "2001-04-01T08:31:00.000Z"} {
		n.sub(archiver.FormatTime(ts), "<local "+ts[11:16]+">")
	}

	// route: POST /api/threads/archive
	eventually(t, 30*time.Second, "archiver up", func() bool {
		return c.post("/api/threads/archive", nil).Want(200, 503).Status == 200
	})
	var name, body string
	eventually(t, 30*time.Second, "thread archived", func() bool {
		name, body = b54Find(dir, tid)
		return name != ""
	})
	lines = append(lines, "file "+n.str(name))
	for _, l := range strings.Split(body, "\n") {
		lines = append(lines, "| "+n.str(l))
	}
	if f, _ := b54Find(dir, cron); f != "" {
		lines = append(lines, "cron archived "+n.str(f))
	}
	// The state file is written once the whole pass ends, after the
	// thread's file: wait for it rather than racing the pass.
	stateUp := false
	for end := time.Now().Add(10 * time.Second); !stateUp && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		_, err := os.Stat(filepath.Join(dir, ".archive-state.json"))
		stateUp = err == nil
	}
	if !stateUp {
		lines = append(lines, "no state file")
	}

	// A turn's end archives its thread once the turn settles (20 s).
	ws := wsDial(t, "/ws/threads")
	turn := str(ctThread(t, c, map[string]any{"model": model})["id"])
	n.add(turn, "<turn>")
	t.Cleanup(func() {
		if f, _ := b54Find(dir, turn); f != "" {
			os.Remove(filepath.Join(dir, f))
		}
	})
	llm.On(tfStream("ct-b54-turn"), mockllm.Reply{Text: "b54 reply"})
	tfTurn(t, ws, turn, model, "ct-b54-turn")
	eventually(t, 60*time.Second, "turn archived", func() bool {
		name, body = b54Find(dir, turn)
		return name != ""
	})
	_, after, _ := strings.Cut(body, "\n---\n")
	for _, l := range strings.Split(body[:len(body)-len(after)], "\n") {
		if strings.HasPrefix(l, "messageCount:") || strings.HasPrefix(l, "threadId:") {
			lines = append(lines, "turn "+n.str(l))
		}
	}
	for _, l := range strings.Split(after, "\n") {
		lines = append(lines, "turn | "+b54Time.ReplaceAllString(l, "(<time>)"))
	}

	if ctServer() == "go" && b24HasLog(t) {
		needle := "[ThreadArchiver] Started in Go (B54)"
		eventually(t, 10*time.Second, needle, func() bool { return b27Count(t, 0, needle) >= 1 })
	}
	// go-bridge(turn-finish): a Go turn reports its end to the Go archiver
	// itself (internal/turns/archive.go), unless ALMA_NODE_TURN_ARCHIVE=1.
	if b24HasLog(t) {
		inGo := b24Turns() && os.Getenv("ALMA_NODE_TURN_ARCHIVE") != "1"
		has := strings.Contains(b24Log(t), "[turn-finish] thread "+turn+": archive reported in Go")
		if has != inGo {
			t.Errorf("thread %s: Go reported the archive = %v, want %v (mode %s, ALMA_NODE_TURN_ARCHIVE=%q)", turn, has, inGo, ctServer(), os.Getenv("ALMA_NODE_TURN_ARCHIVE"))
		}
	}
	goldenCompare(t, "archive_b54.golden", lines)
}
