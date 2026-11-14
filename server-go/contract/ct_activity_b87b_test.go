//go:build contract

package contract

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// B87b: the activity routes that call the tool model — analyze, suggestions
// and the daily report — against mockllm, on sessions seeded straight into
// the store. Seeded sessions are never 'pending', so Node's background
// analyzer loop leaves them alone.

func ctActivityPrompts(llm *mockllm.Server) []string {
	var out []string
	for _, r := range llm.RequestsOf(mockllm.KindChat) {
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content any    `json:"content"`
			} `json:"messages"`
		}
		_ = json.Unmarshal(r.Body, &req)
		var b strings.Builder
		for _, m := range req.Messages {
			switch c := m.Content.(type) {
			case string:
				b.WriteString(c)
			case []any:
				for _, p := range c {
					if pm, ok := p.(map[string]any); ok {
						b.WriteString(str(pm["text"]))
					}
				}
			}
			b.WriteString("\n§\n")
		}
		out = append(out, b.String())
	}
	return out
}

func TestCtActivityModelB87b(t *testing.T) {
	c := newClient(t)
	arConfig(t, c) // creates the store
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	mcToolModel(t, c, model)
	db := ctDB(t)

	// 2002-03-04 10:00 local: a past day of its own for the report.
	const day = "2002-03-04"
	t0 := time.Date(2002, 3, 4, 10, 0, 0, 0, time.Local).UnixMilli()
	id := uniq("ct-b87b-rich")
	low := uniq("ct-b87b-low")
	recent := uniq("ct-b87b-recent")
	t.Cleanup(func() {
		for _, s := range []string{id, low, recent} {
			db.Exec(`DELETE FROM activity_events WHERE session_id = ?`, s)
			db.Exec(`DELETE FROM activity_ocr_frames WHERE session_id = ?`, s)
			db.Exec(`DELETE FROM activity_snapshots WHERE session_id = ?`, s)
			db.Exec(`DELETE FROM activity_sessions WHERE id = ?`, s)
		}
	})
	ctExec(t, db, `INSERT INTO activity_sessions (id, started_at, ended_at, duration_ms, app_names, event_count, snapshot_count, analysis_status, created_at, updated_at)
		VALUES (?, ?, ?, 120000, '["Code","Safari"]', 25, 4, 'skipped', 1, 1)`, id, t0, t0+120000)
	ev := func(n int, kind, app, data string) {
		var a any
		if app != "" {
			a = app
		}
		ctExec(t, db, `INSERT INTO activity_events (id, session_id, timestamp, kind, app_name, data, created_at) VALUES (?, ?, ?, ?, ?, ?, 1)`,
			id+"-e"+string(rune('a'+n)), id, t0+int64(n)*1000, kind, a, data)
	}
	ev(0, "app_focus", "Code", `{}`)
	ev(1, "window_title", "Code", `{"title":"  main.go — alma  "}`)
	ev(2, "browser_visit", "Safari", `{"url":"https://github.com/yetone/alma/pull/42","title":" Port analyzer "}`)
	ctExec(t, db, `INSERT INTO activity_snapshots (id, session_id, timestamp, file_path, created_at) VALUES (?, ?, ?, '/nonexistent/ct.jpg', 1)`, id+"-snap", id, t0)
	ocr := func(n int, text string) {
		ctExec(t, db, `INSERT INTO activity_ocr_frames (id, snapshot_id, session_id, text, created_at) VALUES (?, ?, ?, ?, ?)`,
			id+"-o"+string(rune('a'+n)), id+"-snap", id, text, n)
	}
	ocr(0, "  func processSession(ctx context.Context) error  ")
	ocr(1, "func processSession(ctx context.Context) error")
	ocr(2, "PR #42 Port the analyzer to Go 端口")

	// route: POST /api/activity-recorder/sessions/:id/analyze
	// Below the threshold: skipped without a model call.
	ctExec(t, db, `INSERT INTO activity_sessions (id, started_at, ended_at, duration_ms, event_count, snapshot_count, analysis_status, created_at, updated_at)
		VALUES (?, ?, ?, 1000, 1, 0, 'pending', 1, 1)`, low, t0, t0+1000)
	got := c.post("/api/activity-recorder/sessions/"+low+"/analyze", map[string]any{}).Want(200).Obj()
	if got["analysisStatus"] != "skipped" || got["analysisDescription"] != "Below threshold — not analyzed." || got["analysisError"] != nil || len(llm.RequestsOf(mockllm.KindChat)) != 0 {
		t.Errorf("low session = %v", got)
	}

	// Worth it: the reply is sanitized. A title cut inside a surrogate pair
	// stores the lone half (ED A0 BD in the TEXT column), read back as three
	// U+FFFD. No memory candidates (so worthMemory is false and nothing is
	// pushed to the memory store).
	title := strings.Repeat("t", 159) + "😀"
	reply, _ := json.Marshal(map[string]any{
		"worth": true, "title": title, "description": " Ported the analyzer. ", "worthKnowledge": 1, "isMeeting": false,
		"topics":     []any{" go ", 3, "", "sqlite"},
		"highlights": []any{"h1", "h2", "h3", "h4"},
		"entities":   map[string]any{"prs": []any{map[string]any{"label": " #42 ", "repo": "yetone/alma"}}, "urls": []any{"https://alma.now", "ftp://x"}},
	})
	llm.SetDefault(mockllm.Reply{Text: "Here:\n```json\n" + string(reply) + "\n```"})
	got = c.post("/api/activity-recorder/sessions/"+id+"/analyze", map[string]any{}).Want(200).Obj()
	assertShape(t, "analyzed", got, obj{
		"id": id, "analysisStatus": "analyzed", "analysisTitle": strings.Repeat("t", 159) + "\uFFFD\uFFFD\uFFFD",
		"analysisDescription": " Ported the analyzer. ", "analysisModel": model, "analysisError": "null",
		"worthMemory": false, "worthKnowledge": true, "isMeeting": false, "analyzedAt": "number",
		"topics": arr{"string"}, "highlights": arr{"string"},
	})
	if b, _ := json.Marshal(got["topics"]); string(b) != `["go","sqlite"]` {
		t.Errorf("topics = %s", b)
	}
	if b, _ := json.Marshal(got["highlights"]); string(b) != `["h1","h2","h3"]` {
		t.Errorf("highlights = %s", b)
	}
	var ents, titleHex string
	if err := db.QueryRow(`SELECT entities, hex(analysis_title) FROM activity_sessions WHERE id = ?`, id).Scan(&ents, &titleHex); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(titleHex, "74EDA0BD") || len(titleHex) != 2*162 {
		t.Errorf("analysis_title bytes = %s", titleHex)
	}
	const wantEnts = `{"prs":[{"label":"#42","repo":"yetone/alma"}],"issues":[],"commits":[],"people":[],` +
		`"identifiers":[],"repos":[],"versions":[],"events":[],"decisions":[],"urls":["https://alma.now"]}`
	if ents != wantEnts {
		t.Errorf("entities\n%s\nwant\n%s", ents, wantEnts)
	}
	prompts := ctActivityPrompts(llm)
	if len(prompts) != 1 {
		t.Fatalf("analyze prompts = %d", len(prompts))
	}
	started := time.UnixMilli(t0).UTC().Format("2006-01-02T15:04:05.000Z")
	for _, want := range []string{
		"Session " + id + "\nStarted: " + started + "\nDuration: 120s\nApps: Code, Safari\nEvents: 25  Snapshots: 4\n\n",
		"Browser visits (URL + tab title):\n",
		"https://github.com/yetone/alma/pull/42  —  Port analyzer",
		"OCR text (deduped across frames):\nfunc processSession(ctx context.Context) error\n---\nPR #42 Port the analyzer to Go 端口",
	} {
		if !strings.Contains(prompts[0], want) {
			t.Errorf("analyze prompt lacks %q:\n%s", want, prompts[0])
		}
	}

	// Not worth: not_worth, flags off, the empty title stored as null.
	llm.SetDefault(mockllm.Reply{Text: `{"worth":false,"title":"","description":"meh"}`})
	got = c.post("/api/activity-recorder/sessions/"+low+"/analyze", map[string]any{}).Want(200).Obj()
	if got["analysisStatus"] != "skipped" {
		t.Errorf("low again = %v", got) // still below the threshold
	}
	ctExec(t, db, `UPDATE activity_sessions SET duration_ms = 600000, event_count = 40 WHERE id = ?`, low)
	got = c.post("/api/activity-recorder/sessions/"+low+"/analyze", map[string]any{}).Want(200).Obj()
	assertShape(t, "not worth", got, obj{
		"analysisStatus": "not_worth", "analysisTitle": "null", "analysisDescription": "meh",
		"worthMemory": false, "analysisModel": model, "analysisError": "null",
	})
	// An unparsable reply fails the session.
	llm.SetDefault(mockllm.Reply{Text: "no json here"})
	got = c.post("/api/activity-recorder/sessions/"+low+"/analyze", map[string]any{}).Want(200).Obj()
	assertShape(t, "unparsable", got, obj{"analysisStatus": "failed", "analysisError": "LLM did not return parseable JSON"})
	// In the report below it counts as a session, not an analyzed one.
	ctExec(t, db, `UPDATE activity_sessions SET analysis_status = 'skipped' WHERE id = ?`, low)

	// route: GET /api/activity-recorder/suggestions
	now := time.Now().UnixMilli()
	ctExec(t, db, `INSERT INTO activity_sessions (id, started_at, analysis_status, analysis_title, analysis_description, project, topics, highlights, created_at, updated_at)
		VALUES (?, ?, 'analyzed', ' Port analyzer ', ' Moved processSession to Go ', 'alma', '["go","sqlite"]', '["shipped"]', 1, 1)`, recent, now-1000)
	llm.SetDefault(mockllm.Reply{Text: "```json\n[\" Review PR #42 \", 3, \"\", \"" + strings.Repeat("y", 121) + "\", \"a\", \"b\", \"c\", \"d\"]\n```"})
	n0 := len(ctActivityPrompts(llm))
	sg := c.get("/api/activity-recorder/suggestions?force=1").Want(200).Obj()
	if b, _ := json.Marshal(sg); string(b) != `{"suggestions":["Review PR #42","a","b","c","d"]}` {
		t.Errorf("suggestions = %s", b)
	}
	prompts = ctActivityPrompts(llm)
	if len(prompts) != n0+1 || !strings.Contains(prompts[n0], "- [alma] Port analyzer (go, sqlite) — shipped\n  Moved processSession to Go") {
		t.Errorf("suggestions prompt = %v", prompts[n0:])
	}
	// Cached for the same model: no second call.
	c.get("/api/activity-recorder/suggestions").Want(200)
	if n := len(ctActivityPrompts(llm)); n != n0+1 {
		t.Errorf("suggestions not cached: %d calls", n-n0)
	}
	// A reply that is not an array: no suggestions.
	llm.SetDefault(mockllm.Reply{Text: `{"not":"an array"}`})
	if b, _ := json.Marshal(c.get("/api/activity-recorder/suggestions?force=true").Want(200).Obj()); string(b) != `{"suggestions":[]}` {
		t.Errorf("suggestions for an object = %s", b)
	}

	// route: GET /api/activity-recorder/report/:dateKey
	narrative := "# " + day + "\n\n## alma\n\n" + strings.TrimSpace(strings.Repeat("Shipped the analyzer port. ", 5))
	llm.SetDefault(mockllm.Reply{Text: "  " + narrative + "  "})
	n0 = len(ctActivityPrompts(llm))
	rep := c.get("/api/activity-recorder/report/" + day + "?format=json&force=1").Want(200).Obj()
	assertShape(t, "report", rep, obj{
		"dateKey": day, "markdown": narrative, "isPartial": false, "model": model, "generatedAt": "number",
		"stats": obj{"sessionCount": 2.0, "analyzedCount": 1.0, "totalActiveMinutes": 12.0, "clusterCount": 1.0, "topApps": arr{obj{"app": "Code", "minutes": 2.0}}},
	})
	prompts = ctActivityPrompts(llm)
	if len(prompts) != n0+1 || !strings.Contains(prompts[n0], "Here is the structured skeleton. Rewrite it into the final journal") {
		t.Errorf("report prompts = %v", prompts[n0:])
	}
	// Cached now: the same markdown, model null, no model call; markdown format too.
	again := c.get("/api/activity-recorder/report/" + day + "?format=json").Want(200).Obj()
	if again["markdown"] != narrative || again["model"] != nil {
		t.Errorf("cached report = %v", again)
	}
	r := c.get("/api/activity-recorder/report/" + day).Want(200)
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "text/markdown") || string(r.Body) != narrative {
		t.Errorf("markdown report = %q", r.Body)
	}
	if n := len(ctActivityPrompts(llm)); n != n0+1 {
		t.Errorf("cached report called the model: %d", n-n0)
	}
	// skeletonOnly skips the model; a failed call falls back to the skeleton.
	sk := c.get("/api/activity-recorder/report/" + day + "?format=json&force=1&skeletonOnly=1").Want(200).Obj()
	if md := str(sk["markdown"]); !strings.HasPrefix(md, "# "+day) || md == narrative || sk["model"] != nil {
		t.Errorf("skeleton report = %v", sk)
	}
	llm.SetDefault(mockllm.Reply{Status: 500, ErrorMessage: "down"})
	fail := c.get("/api/activity-recorder/report/" + day + "?format=json&force=1").Want(200).Obj()
	if md := str(fail["markdown"]); md != str(sk["markdown"]) || fail["model"] != model {
		t.Errorf("failed-call report = %v", fail)
	}
	if n := len(ctActivityPrompts(llm)); n < n0+2 {
		t.Errorf("forced report made no call: %d", n-n0)
	}
}
