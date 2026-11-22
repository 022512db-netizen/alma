//go:build contract

package contract

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// TestCtTurnUserSave (PLAN.md "S4"): the user row a turn begins with —
// prepareTurn's step 1 (persistUIMessageImages, the insert position from the
// activePath or the edited row, the insert, its indexing, the user
// message_added, the title scheduling) and the thread_updated after the
// history read. Each send records, byte for byte after id/time
// normalisation, the user message_added and thread_updated payloads and the
// order of the thread's events up to thread_generating:true; after the turn,
// the activePath and savedTails. An inline PNG is rewritten to a gallery
// cache URL whose file is served; the text is found by the thread search.
//
// The golden is recorded in node mode and is the same in every mode. In go
// mode with S4a on, the server log carries "[turns-s4] ... user row R saved
// in Go" for each send; in every other mode it carries none.
func TestCtTurnUserSave(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	model := b5Provider(t, c, llm, "openai", nil, nil)
	ws := wsDial(t, "/ws/threads")
	r := &b23Rec{t: t, c: c, ws: ws, n: newB22Norm()}
	tag := uniq("ctus")
	r.n.add(tag, "<tag>")
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	r.n.add(tid)
	from := b25LogLen(t)

	port := regexp.MustCompile(`http://localhost:\d+/`)
	// The wire/token calibration follows the measured usage, not the save.
	ratio := regexp.MustCompile(`"wireTokenRatio":[0-9.e+-]+`)
	// The fixed overhead is the size of this machine's system prompt and
	// tool catalog (18507 on mac1, 18090 on WSL): only that it was measured
	// (a positive integer) belongs in the golden.
	overhead := regexp.MustCompile(`"fixedOverheadTokens":[1-9][0-9]*`)
	norm := func(s string) string {
		s = ratio.ReplaceAllString(port.ReplaceAllString(r.n.str(s), "http://localhost:<port>/"), `"wireTokenRatio":<n>`)
		return overhead.ReplaceAllString(s, `"fixedOverheadTokens":<n>`)
	}
	r.n.add(model, "<model>")
	learn := func() {
		th := c.get("/api/threads/" + esc(tid)).Want(200).Obj()
		r.n.learn(th)
		r.n.add(str(th["workspaceId"]), "<workspace>")
	}
	var users []string
	send := func(name string, data map[string]any) {
		t.Helper()
		learn()
		data["threadId"] = tid
		data["model"] = model
		data["enabledMCPServerIds"] = []any{}
		mark := tfSend(ws, "generate_response", data)
		turnEvents(t, ws, mark, tid)
		tfIdle(t, c, tid)
		r.line(name)
		var types []string
		for _, raw := range ws.rawSince(mark) {
			var m map[string]any
			if json.Unmarshal([]byte(raw), &m) != nil {
				continue
			}
			typ := str(m["type"])
			if dig(m, "data", "id") != tid && dig(m, "data", "threadId") != tid {
				continue
			}
			if strings.HasPrefix(typ, "title_") || typ == "time_clues_changed" {
				continue // async: their place follows the title model / clue reader
			}
			if typ == "message_updated" && dig(m, "data", "metadata", "memoryExtracted") == true {
				continue // async: an earlier turn's memory job (G5c-3), timed by the job
			}
			if typ == "thread_generating" && dig(m, "data", "isGenerating") == true {
				types = append(types, typ+":true")
				break
			}
			types = append(types, typ)
			var env struct {
				Data json.RawMessage `json:"data"`
			}
			_ = json.Unmarshal([]byte(raw), &env)
			switch {
			case typ == "message_added" && dig(m, "data", "message", "role") == "user":
				id := str(dig(m, "data", "id"))
				users = append(users, id)
				r.rowLabel(id)
				r.line("  message_added " + norm(string(env.Data)))
			case typ == "thread_updated":
				if list, ok := dig(m, "data", "metadata", "activePath").([]any); ok {
					for _, x := range list {
						r.rowLabel(str(x))
					}
				}
				r.line("  thread_updated " + norm(string(env.Data)))
			}
		}
		r.line("  events " + strings.Join(types, " "))
		learn()
		r.b25Meta(tid)
	}

	send("first", map[string]any{
		"userMessage":         tfUser("hello " + tag),
		"userMessageMetadata": map[string]any{"sentAtTimeZone": "Asia/Tokyo", "client": "ct"},
	})
	send("second", map[string]any{"userMessage": tfUser("second " + tag)})
	if len(users) != 2 {
		t.Fatalf("user rows %v", users)
	}
	send("edit", map[string]any{"replaceMessageId": users[1], "userMessage": tfUser("edited " + tag)})
	// A 1x1 PNG.
	png := "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="
	send("image", map[string]any{"userMessage": map[string]any{"role": "user", "parts": []any{
		map[string]any{"type": "file", "mediaType": "image/png", "filename": "dot.png", "url": "data:image/png;base64," + png},
		map[string]any{"type": "text", "text": "look " + tag},
	}}})
	if len(users) != 4 {
		t.Fatalf("user rows %v", users)
	}

	th := c.get("/api/threads/" + esc(tid)).Want(200).Obj()
	msgs, _ := th["messages"].([]any)
	var cached string
	for _, m := range msgs {
		if str(dig(m, "id")) != users[3] {
			continue
		}
		parts, _ := dig(m, "message", "parts").([]any)
		for _, p := range parts {
			if u := str(dig(p, "url")); strings.Contains(u, "/api/gallery/cache/") {
				cached = u[strings.Index(u, "/api/gallery/cache/"):]
			}
		}
	}
	if cached == "" {
		t.Fatalf("image part was not persisted to the gallery cache")
	}
	r.line("image file " + itoa(c.get(cached).Status))

	eventually(t, 10*time.Second, "search hit", func() bool {
		body := string(c.get("/api/search/threads?hits=2&q=" + esc("edited "+tag)).Want(200).Body)
		return strings.Contains(body, tid)
	})
	r.line("search hit")
	b24UserSaveLog(t, from, tid, users)
	goldenCompare(t, "turn-user-save.golden.txt", r.lines)
}

// b24UserSaveLog checks who saved each user row: Go (S4a, go mode with the
// step on) or Node.
func b24UserSaveLog(t *testing.T, from int, tid string, users []string) {
	t.Helper()
	if !b24HasLog(t) {
		return
	}
	l := b24Log(t)
	if from > len(l) {
		from = len(l)
	}
	l = l[from:]
	for _, id := range users {
		needle := "[turns-s4] thread " + tid + ": user row " + id + " saved in Go"
		has := strings.Contains(l, needle)
		if has != ctUserSaveInGo() {
			t.Errorf("user row %s saved in Go: %v, want %v (mode %s)", id, has, ctUserSaveInGo(), ctServer())
		}
	}
}

// ctUserSaveInGo: Go saves the user row only in TURNS mode with S4a on.
func ctUserSaveInGo() bool {
	return b24Turns() && os.Getenv("ALMA_NODE_GEN_USER_SAVE") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}
