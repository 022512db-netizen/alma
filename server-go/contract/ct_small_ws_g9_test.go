//go:build contract

package contract

import (
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// G9: the frames of the small broadcast channels — /ws/skills, /ws/memory,
// /ws/mcp-resources and /ws/debug-sse — byte for byte. The other tests
// check what the events carry; this one records them raw, so key order,
// the timestamp format and the frame shape are pinned too. The timestamp is
// replaced only when it is an ISO string with milliseconds and a Z, as
// Node's new Date().toISOString() writes it.

var (
	g9FrameTS = regexp.MustCompile(`"timestamp":"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z"\}$`)
	g9ISO     = regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?Z`)
	g9GenID   = regexp.MustCompile(`\b[0-9a-zA-Z]{17,24}\b`)
	g9Ms      = regexp.MustCompile(`"(durationMs|duration|elapsedMs)":\d+`)
	g9TestMsg = regexp.MustCompile(`test-\d{13}-[0-9a-z]+`)
	// mockllm counts the prompt by its length, which other tests' state moves.
	g9Tokens = regexp.MustCompile(`((?:prompt|total)_tokens\\?":)\d+`)
)

func (r *b32Rec) g9frame(label, raw string) {
	s := g9FrameTS.ReplaceAllString(raw, `"timestamp":"<TS>"}`)
	s = r.norm(s)
	s = g9ISO.ReplaceAllString(s, "<ISO>")
	s = g9Ms.ReplaceAllString(s, `"$1":<MS>`)
	s = g9TestMsg.ReplaceAllString(s, "<MSGID>")
	s = g9Tokens.ReplaceAllString(s, `${1}<N>`)
	// Generated ids have a digit; long keys (archivedSimilarity) do not.
	s = g9GenID.ReplaceAllStringFunc(s, func(m string) string {
		if strings.ContainsAny(m, "0123456789") {
			return "<ID>"
		}
		return m
	})
	r.lines = append(r.lines, label+" "+s)
}

// g9Elem returns the JSON object inside raw that starts with `{"id":"<id>"`,
// with the bytes before and after it cut to "…".
func g9Elem(raw, id string) (string, bool) {
	i := strings.Index(raw, `{"id":"`+id+`"`)
	if i < 0 {
		return "", false
	}
	depth, inStr, esc := 0, false, false
	for j := i; j < len(raw); j++ {
		ch := raw[j]
		switch {
		case esc:
			esc = false
		case inStr && ch == '\\':
			esc = true
		case ch == '"':
			inStr = !inStr
		case inStr:
		case ch == '{':
			depth++
		case ch == '}':
			depth--
			if depth == 0 {
				return raw[i : j+1], true
			}
		}
	}
	return "", false
}

// g9Frames waits for a frame pred accepts, lets the stragglers in, then
// returns every raw frame after mark that keep accepts.
func g9Frames(t *testing.T, w *ctWS, mark int, what string, pred func(map[string]any) bool, keep func(map[string]any) bool) []string {
	t.Helper()
	w.waitFor(mark, 15*time.Second, what, pred)
	w.synced()
	time.Sleep(300 * time.Millisecond)
	msgs, raws := w.since(mark), w.rawSince(mark)
	var out []string
	for i, m := range msgs {
		if i < len(raws) && keep(m) {
			out = append(out, raws[i])
		}
	}
	return out
}

func TestCtSmallWsG9Skills(t *testing.T) {
	c := newClient(t)
	ctSkillsCleanup(t, c)
	// route: WS /ws/skills
	a := wsDial(t, "/ws/skills")
	b := wsDial(t, "/ws/skills")
	root := ctPersonalSkillsPath(t, c)
	name := uniq("ct-g9-skill")
	dir := ctWriteSkill(t, root, name, ctSkillMD(name, "A G9 skill", "", "\nBody.\n"))
	id := ctSkillID(dir)
	rec := &b32Rec{repl: []string{dir, "<DIR>", id, "<SKILL>", name, "<NAME>"}}
	skills := func(m map[string]any) bool { return strings.HasPrefix(str(m["type"]), "skill") }

	ma, mb := a.mark(), b.mark()
	c.post("/api/skills/refresh", map[string]any{}).Want(200)
	ra := g9Frames(t, a, ma, "skills_refreshed", isType("skills_refreshed"), skills)
	rb := g9Frames(t, b, mb, "skills_refreshed", isType("skills_refreshed"), skills)
	rec.line("refresh: %d frames, both clients alike: %v", len(ra), strings.Join(ra, "\n") == strings.Join(rb, "\n"))
	for _, raw := range ra {
		const pre = `{"type":"skills_refreshed","data":[`
		el, ok := g9Elem(raw, id)
		rec.line("  prefix ok: %v, suffix: %s", strings.HasPrefix(raw, pre), g9FrameTS.ReplaceAllString(raw[strings.LastIndex(raw, "]"):], `"timestamp":"<TS>"}`))
		if ok {
			rec.g9frame("  skill:", el)
		}
	}

	// route: PUT /api/skills/:id
	ma = a.mark()
	c.put("/api/skills/"+esc(id), map[string]any{"enabled": false}).Want(200)
	for _, raw := range g9Frames(t, a, ma, "skill_updated", isType("skill_updated"), skills) {
		rec.g9frame("disable:", raw)
	}
	ma = a.mark()
	c.put("/api/skills/"+esc(id), map[string]any{"sortOrder": 7}).Want(200)
	for _, raw := range g9Frames(t, a, ma, "skill_updated", isType("skill_updated"), skills) {
		rec.g9frame("sort:", raw)
	}

	// route: DELETE /api/skills/:id
	ma = a.mark()
	c.del("/api/skills/" + esc(id)).Want(204)
	for _, raw := range g9Frames(t, a, ma, "skill_deleted", isType("skill_deleted"), skills) {
		if strings.HasPrefix(raw, `{"type":"skills_refreshed"`) {
			_, has := g9Elem(raw, id)
			rec.line("delete: skills_refreshed, still lists the skill: %v", has)
			continue
		}
		rec.g9frame("delete:", raw)
	}
	goldenCompare(t, "small_ws_g9_skills.golden", rec.lines)
}

func TestCtSmallWsG9Memory(t *testing.T) {
	c := newClient(t)
	_, model := ctMemoryEmbedder(t, c)
	// route: WS /ws/memory
	w := wsDial(t, "/ws/memory")
	w2 := wsDial(t, "/ws/memory")
	rec := &b32Rec{}
	all := func(map[string]any) bool { return true }

	th := ctThread(t, c, nil)
	tid := str(th["id"])
	rec.repl = append(rec.repl, tid, "<THREAD>")
	mark, mark2 := w.mark(), w2.mark()
	r := c.post("/api/threads/"+esc(tid)+"/inject-test-message", map[string]any{
		"role": "assistant", "parts": []any{map[string]any{"type": "text", "text": "ct-g9-injected"}},
	}).Want(200).Obj()
	rec.repl = append(rec.repl, str(r["messageId"]), "<MSG>")
	inj := g9Frames(t, w, mark, "message_added", isType("message_added"), all)
	inj2 := g9Frames(t, w2, mark2, "message_added", isType("message_added"), all)
	rec.line("inject: both clients alike: %v", strings.Join(inj, "\n") == strings.Join(inj2, "\n"))
	for _, raw := range inj {
		rec.g9frame("inject:", raw)
	}

	// One memory, so the rebuild's progress is the same every run.
	c.del("/api/memories").Want(200)
	ctMemory(t, c, map[string]any{"content": uniq("ct g9 memory")})
	mark = w.mark()
	// route: POST /api/memories/rebuild
	c.post("/api/memories/rebuild", map[string]any{}).Want(200)
	for _, raw := range g9Frames(t, w, mark, "rebuild end", func(e map[string]any) bool {
		s := dig(e, "data", "status")
		return isType("memory-rebuild-progress")(e) && (s == "completed" || s == "error")
	}, isType("memory-rebuild-progress")) {
		rec.g9frame("rebuild:", raw)
	}

	ctPatchSettingsUndo(t, c, map[string]any{"memory": map[string]any{"toolModel": model, "sleep": map[string]any{
		"enabled": true, "dailyTime": "23:59", "llmEnabled": false, "similarityMergeThreshold": 2, "dedupAcrossUserIds": false,
	}}})
	eventually(t, 60*time.Second, "no sleep cycle running", func() bool {
		return c.get("/api/memories/sleep/status").Want(200).Obj()["sleeping"] == false
	})
	mark = w.mark()
	// route: POST /api/memories/sleep/run
	res := c.post("/api/memories/sleep/run", map[string]any{})
	if run := str(dig(res.Obj(), "run", "id")); run != "" {
		rec.repl = append(rec.repl, run, "<RUN>")
	}
	for _, raw := range g9Frames(t, w, mark, "sleep completed", isType("memory-sleep-completed"), func(m map[string]any) bool {
		return strings.HasPrefix(str(m["type"]), "memory-sleep-")
	}) {
		rec.g9frame("sleep:", raw)
	}
	goldenCompare(t, "small_ws_g9_memory.golden", rec.lines)
}

func TestCtSmallWsG9MCPResources(t *testing.T) {
	c := newClient(t)
	name := ctMCPServer(t, c)
	// route: WS /ws/mcp-resources
	a := wsDial(t, "/ws/mcp-resources")
	b := wsDial(t, "/ws/mcp-resources")
	rec := &b32Rec{repl: []string{name, "<SERVER>"}}
	mine := func(m map[string]any) bool { return dig(m, "data", "serverName") == name }

	ma, mb := a.mark(), b.mark()
	c.post("/api/mcp-client/resources/subscribe", map[string]any{"serverName": name, "uri": ctMCPHelloURI}).Want(200)
	upd := func(m map[string]any) bool { return m["type"] == "resource_updated" && mine(m) }
	ra := g9Frames(t, a, ma, "resource_updated", upd, mine)
	rb := g9Frames(t, b, mb, "resource_updated", upd, mine)
	rec.line("subscribe: both clients alike: %v", strings.Join(ra, "\n") == strings.Join(rb, "\n"))
	for _, raw := range ra {
		rec.g9frame("subscribe:", raw)
	}
	c.delBody("/api/mcp-client/resources/subscribe", map[string]any{"serverName": name, "uri": ctMCPHelloURI}).Want(200)

	ma = a.mark()
	c.post("/api/tools/invoke", map[string]any{"name": name + "__touch_resources", "args": map[string]any{}}).Want(200)
	for _, raw := range g9Frames(t, a, ma, "resources_list_changed", func(m map[string]any) bool {
		return m["type"] == "resources_list_changed" && mine(m)
	}, mine) {
		rec.g9frame("touch:", raw)
	}
	goldenCompare(t, "small_ws_g9_mcp_resources.golden", rec.lines)
}

func TestCtSmallWsG9DebugSSE(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	th := ctThread(t, c, map[string]any{"model": model})
	tid := str(th["id"])
	llm.On(mockllm.MatchUserText("ct-g9-debug"), mockllm.Reply{Text: "g9 debug reply", ChunkSize: 4})
	// route: WS /ws/debug-sse
	a := wsDial(t, "/ws/debug-sse")
	b := wsDial(t, "/ws/debug-sse")
	ma, mb := a.mark(), b.mark()
	tws := wsDial(t, "/ws/threads")
	evs := turnEvents(t, tws, generate(t, tws, tid, model, "ct-g9-debug"), tid)
	if indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatalf("turn did not complete; types %v", evTypes(evs))
	}
	api := func(m map[string]any) bool { return m["source"] == "api" }
	ra := g9Frames(t, a, ma, "api line", api, api)
	rb := g9Frames(t, b, mb, "api line", api, api)
	rec := &b32Rec{repl: []string{tid, "<THREAD>"}}
	rec.line("api lines alike on both clients: %v", strings.Join(ra, "\n") == strings.Join(rb, "\n"))
	for _, raw := range ra {
		rec.g9frame("api:", raw)
	}
	// Every frame is {line, source}, in that order; the sources seen.
	seen := map[string]bool{}
	shapeOK := true
	for i, m := range a.since(ma) {
		raw := a.rawSince(ma)[i]
		if !strings.HasPrefix(raw, `{"line":`) || !strings.HasSuffix(raw, `,"source":"`+str(m["source"])+`"}`) {
			shapeOK = false
		}
		seen[str(m["source"])] = true
	}
	var srcs []string
	for s := range seen {
		srcs = append(srcs, s)
	}
	sort.Strings(srcs)
	rec.line("frames are {line, source}: %v; sources %v", shapeOK, srcs)
	goldenCompare(t, "small_ws_g9_debug_sse.golden", rec.lines)
}
