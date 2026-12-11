package herdr

// agy's sessions through the chat routes and the rewind rail: its points
// and turns from what its chat shows (its own rewinds applied), and the
// branch a rewind starts named in session_id.

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/herdrtranscript"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

const agySession = "0f1e2d3c-4b5a-4968-8778-695a4b3c2d1e"

func agyRow(step int, typ, at, content string) string {
	o := jsonx.NewObject()
	o.Set("step_index", step)
	source := "MODEL"
	if typ == "USER_INPUT" {
		source = "USER_EXPLICIT"
		content = "<USER_REQUEST>\n" + content + "\n</USER_REQUEST>"
	}
	o.Set("source", source)
	o.Set("type", typ)
	o.Set("status", "DONE")
	o.Set("created_at", at)
	o.Set("content", content)
	if typ == "PLANNER_RESPONSE" {
		o.Set("tool_calls", []any{})
	}
	return jsonx.MarshalString(o)
}

var agyRows = []string{
	agyRow(0, "USER_INPUT", "2026-11-30T10:00:00Z", "make a.txt"),
	agyRow(1, "PLANNER_RESPONSE", "2026-11-30T10:00:10Z", "made it"),
	agyRow(2, "USER_INPUT", "2026-11-30T10:01:00Z", "now b.txt"),
	agyRow(3, "PLANNER_RESPONSE", "2026-11-30T10:01:10Z", "done"),
}

func appendRows(t *testing.T, file string, rows ...string) {
	t.Helper()
	f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(strings.Join(rows, "\n") + "\n"); err != nil {
		t.Fatal(err)
	}
}

func fileSize(t *testing.T, file string) int64 {
	t.Helper()
	st, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	return st.Size()
}

func TestAgyChatTurnsAndPoints(t *testing.T) {
	file := filepath.Join(t.TempDir(), "brain", agySession, ".system_generated", "logs", "transcript.jsonl")
	writeRows(t, file, agyRows[:3]...)
	tr := &herdrtranscript.Transcript{Path: file, Format: herdrtranscript.Agy}
	var x TurnIndexes

	turns, err := x.ChatTurns(tr)
	if err != nil || len(turns) != 2 || turns[0] != (ChatTurn{ID: "agy:0", Text: "make a.txt"}) || turns[1] != (ChatTurn{ID: "agy:2", Text: "now b.txt"}) {
		t.Fatalf("turns = %+v, %v", turns, err)
	}
	if k := x.byKey[file]; k.size != fileSize(t, file) || k.end != k.size || k.branch != "" {
		t.Fatalf("index = %+v", k)
	}

	// What came after is read from where the last read ended.
	appendRows(t, file, agyRows[3], agyRow(4, "USER_INPUT", "2026-11-30T10:02:00Z", strings.Repeat("é", 450)))
	turns, err = x.ChatTurns(tr)
	if err != nil || len(turns) != 3 || turns[2].ID != "agy:4" || turns[2].Text != strings.Repeat("é", 400) {
		t.Fatalf("turns after = %+v, %v", turns, err)
	}
	same, _ := x.ChatTurns(tr)
	if &same[0] != &turns[0] {
		t.Fatal("an unchanged file is read again")
	}

	points, err := RewindPoints(tr)
	if err != nil || len(points) != 3 {
		t.Fatalf("points = %+v, %v", points, err)
	}
	p0, p1 := points[0], points[1]
	if p0.ID != "agy:0" || p0.At != -1 || p0.End != -1 || p0.ActivityBefore != nil || *p0.ActivityAfter != isoMs(t, "2026-11-30T10:00:10Z") {
		t.Fatalf("point 0 = %+v", p0)
	}
	if p1.ID != "agy:2" || p1.Time != "2026-11-30T10:01:00Z" || *p1.ActivityBefore != isoMs(t, "2026-11-30T10:00:10Z") || *p1.ActivityAfter != isoMs(t, "2026-11-30T10:01:10Z") {
		t.Fatalf("point 1 = %+v", p1)
	}
	if points[2].ActivityAfter != nil {
		t.Fatalf("point 2 = %+v", points[2])
	}

	// agy rewound to before the second message: a step again from 2 is
	// another branch, read whole, and what was abandoned is gone.
	at := fileSize(t, file)
	appendRows(t, file, agyRow(2, "USER_INPUT", "2026-11-30T10:03:00Z", "b.txt, smaller"))
	turns, err = x.ChatTurns(tr)
	if err != nil || len(turns) != 2 || turns[1] != (ChatTurn{ID: "agy:2", Text: "b.txt, smaller"}) {
		t.Fatalf("turns rewound = %+v, %v", turns, err)
	}
	if k := x.byKey[file]; k.branch != "r"+strconv.FormatInt(at, 10) {
		t.Fatalf("branch = %q, want r%d", k.branch, at)
	}
	points, err = RewindPoints(tr)
	if err != nil || len(points) != 2 || points[1].Text != "b.txt, smaller" {
		t.Fatalf("points rewound = %+v, %v", points, err)
	}
}

func TestAgyChatPage(t *testing.T) {
	reg, _, answer, _ := b83Setup(t)
	file := filepath.Join(t.TempDir(), "brain", agySession, ".system_generated", "logs", "transcript.jsonl")
	writeRows(t, file, agyRows...)
	*answer = [4]string{file, herdrtranscript.Agy, agySession, ""}

	page := jobj(t, b83Get(t, reg, "/api/herdr/chat?pane=p1"))
	if page.Val("session_id") != agySession || page.Val("file") != file {
		t.Fatalf("page = %s", js(page))
	}
	wantJSON(t, page.Val("settings"), `{"model":null,"effort":null,"cwd":null,"gitBranch":null,"permissionMode":null,"contextTokens":null}`)
	wantJSON(t, page.Val("queued"), `[]`)
	end := objOf(page.Val("page")).Val("end")

	at := fileSize(t, file)
	appendRows(t, file, agyRow(2, "USER_INPUT", "2026-11-30T10:03:00Z", "b.txt, smaller"))
	// Rewound after the client's offset: the whole page, on its branch.
	page = jobj(t, b83Get(t, reg, "/api/herdr/chat?pane=p1&since="+jsonx.ToString(end)))
	if page.Val("session_id") != agySession+"~r"+strconv.FormatInt(at, 10) {
		t.Fatalf("rewound = %s", js(page))
	}
	p := objOf(page.Val("page"))
	items := asAnyList(p.Val("items"))
	if p.Val("start") != float64(0) || len(items) != 3 || objOf(items[2]).Val("text") != "b.txt, smaller" {
		t.Fatalf("rewound page = %s", js(p))
	}
}

func TestAgyRewindRoutes(t *testing.T) {
	sandboxGit(t)
	dir, home := t.TempDir(), t.TempDir()
	repo := filepath.Join(t.TempDir(), "repo")
	os.MkdirAll(repo, 0o755)
	testGit(t, repo, "init", "-q")
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0o644)
	testGit(t, repo, "add", "-A")
	testGit(t, repo, "commit", "-qm", "init")
	file := filepath.Join(home, ".gemini", "antigravity-cli", "brain", agySession, ".system_generated", "logs", "transcript.jsonl")
	writeRows(t, file, agyRows...)

	now := isoMs(t, "2026-11-30T10:00:30.000Z")
	cps := NewCheckpoints(filepath.Join(dir, "cp"), nil, func() float64 { return now })
	snap := jobj(t, `{"panes":[{"pane_id":"w1:p1","tab_id":"w1:t1","workspace_id":"w1","agent":"agy","agent_status":"idle","cwd":`+jsonx.MarshalString(repo)+`,"agent_session":{"agent":"agy","kind":"id","value":"`+agySession+`"}}]}`)
	clock := newFakeClock()
	timers := &runtimeTimers{}
	r := NewRuntime(RuntimeOptions{
		DataDir:         dir,
		Old:             snapsClient(snap),
		NoCore:          true,
		Hub:             HerdrHubOptions{Present: func(s string) bool { return s == hereSock }, Home: home, Clock: clock},
		Now:             func() float64 { return now },
		After:           timers.after,
		Every:           timers.everyMs,
		Getenv:          func(string) string { return "" },
		Home:            home,
		Lsof:            noLsof,
		ClaudeProcesses: noClaudes,
		ClaudeDirs:      func() []string { return nil },
		CodexHomes:      func() []string { return nil },
		Finders:         func(o SessionNamersOptions) SessionNamersOptions { return o },
		Checkpoints:     cps,
	})
	r.Calls.Pause = func(int) {}
	r.Calls.Ps = func() string { return "" }
	r.Calls.Kill = func(float64, string) {}
	r.Start()
	t.Cleanup(r.Stop)
	clock.Advance(2e9)
	r.Listener.Wait()
	reg := router.New("")
	s := &Service{DataDir: dir, Hub: newHub().hub, Runtime: r}
	s.Register(reg)

	// No snapshot of the code: agy rewinds its files with its conversation, so only both.
	wantJSON(t, routetest.Obj(t, reg, "GET", "/api/herdr/rewind/points?pane=w1:p1", "", 200),
		`{"supported":true,"conversation":true,"code":false,"agent":"agy","points":[`+
			`{"id":"agy:0","text":"make a.txt","time":"2026-11-30T10:00:00Z","code":false,"modes":["both"]},`+
			`{"id":"agy:2","text":"now b.txt","time":"2026-11-30T10:01:00Z","code":false,"modes":["both"]}]}`)

	// A snapshot between its first turn and the second message.
	if cp, err := cps.Snapshot(context.Background(), repo); err != nil || cp == nil {
		t.Fatal(cp, err)
	}
	wantJSON(t, routetest.Obj(t, reg, "GET", "/api/herdr/rewind/points?pane=w1:p1", "", 200),
		`{"supported":true,"conversation":true,"code":true,"agent":"agy","points":[`+
			`{"id":"agy:0","text":"make a.txt","time":"2026-11-30T10:00:00Z","code":false,"modes":["both","conversation"]},`+
			`{"id":"agy:2","text":"now b.txt","time":"2026-11-30T10:01:00Z","code":true,"modes":["both","conversation","code"]}]}`)
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\ntwo\n"), 0o644)
	wantJSON(t, routetest.Obj(t, reg, "GET", "/api/herdr/rewind/preview?pane=w1:p1&message=agy:2", "", 200), `{"changes":{"files":1,"insertions":0,"deletions":1,"paths":["a.txt"]}}`)

	wantJSON(t, routetest.Obj(t, reg, "GET", "/api/herdr/chat/turns?pane=w1:p1", "", 200),
		`{"session_id":"`+agySession+`","turns":[{"id":"agy:0","text":"make a.txt"},{"id":"agy:2","text":"now b.txt"}]}`)
	at := fileSize(t, file)
	appendRows(t, file, agyRow(2, "USER_INPUT", "2026-11-30T10:03:00Z", "b.txt, smaller"))
	wantJSON(t, routetest.Obj(t, reg, "GET", "/api/herdr/chat/turns?pane=w1:p1", "", 200),
		`{"session_id":"`+agySession+`~r`+strconv.FormatInt(at, 10)+`","turns":[{"id":"agy:0","text":"make a.txt"},{"id":"agy:2","text":"b.txt, smaller"}]}`)
}

func TestAgyChatNodeSource(t *testing.T) {
	for file, lines := range map[string][]string{
		"rewind.ts": {
			"if (transcript.format === 'agy') return agyPoints(transcript);",
			"if (!known || size < known.size || known.branch !== branch) {",
			"known = { size, end: page.end, turns: agyTurns(page.items).map(t => clip(t.id, t.text)), branch };",
			"known = { size: read.offset < size ? -1 : size, end: read.offset, turns: known.turns.concat(agyTurns(read.items).map(t => clip(t.id, t.text))), branch };",
			"return items.filter(it => it.kind === 'user' && !it.queued).map(it => ({ id: it.id, text: it.text ?? '' }));",
			"points.push({ id: it.id, text: it.text ?? '', time: it.time, images: it.images, at: -1, end: -1, activityBefore: lastActive, activityAfter: null });",
		},
		"index.ts": {
			"? ['both', ...(list.length ? (['conversation'] as const) : []), ...(code ? (['code'] as const) : [])]",
			"if (found.transcript.format === 'agy') found.transcript.agyIndexed(agyIndexEntry(found.transcript.path));",
			"session_id: branch ? `${found.sessionId}~${branch}` : found.sessionId,",
			"const session = branch ? `${found.sessionId}~${branch}` : found.sessionId;",
			"return { transcript: new HerdrTranscript(file, this.images, false, 'agy'), sessionId: s.value };",
		},
		"transcript.ts": {
			"if (this.format === 'agy') return withAgyLive(readAgySettings(buf), agyLiveSettings(this.path));",
			"if (this.format !== 'claude') return [];",
		},
	} {
		src := readNodeSource(t, file)
		for _, line := range lines {
			if !strings.Contains(src, line) {
				t.Errorf("%s no longer has %q", file, line)
			}
		}
	}
}
