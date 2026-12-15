package herdrtranscript

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func writeFile(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A config folder with one live Claude (pid 4242, session sess-abcdef12,
// in project), a dead one (pid 7), and a session file.
func modelFixture(t *testing.T) (config, project, transcript string) {
	t.Helper()
	root, _ := filepath.EvalSymlinks(t.TempDir())
	config = filepath.Join(root, "claude")
	project = filepath.Join(root, "project")
	transcript = filepath.Join(config, "projects", "-project", "sess-abcdef12.jsonl")
	writeFile(t, transcript, "")
	writeFile(t, filepath.Join(config, "settings.json"), `{"env":{"ANTHROPIC_DEFAULT_OPUS_MODEL":"glm-4.6"}}`)
	writeFile(t, filepath.Join(project, ".claude", "settings.json"), `{"availableModels":["kimi-k2"]}`)
	writeFile(t, filepath.Join(config, "sessions", "4242.json"), jsonx.MarshalString(obj("sessionId", "sess-abcdef12", "cwd", project+"/")))
	writeFile(t, filepath.Join(config, "sessions", "7.json"), jsonx.MarshalString(obj("sessionId", "sess-dead0000", "cwd", project)))
	writeFile(t, filepath.Join(config, "sessions", "x.json"), `{}`)
	return
}

func TestModelReaderLiveSession(t *testing.T) {
	_, project, transcript := modelFixture(t)
	now := time.Unix(1_000_000, 0)
	reads := 0
	model, effort := "opus", "Max"
	r := &ModelReader{
		ReadProc: func(pid int) *Process {
			reads++
			if pid != 4242 {
				t.Errorf("read pid %d", pid)
			}
			return &Process{Env: [][2]string{{"ANTHROPIC_SMALL_FAST_MODEL", "glm-4.5-air"}}, Model: &model, Effort: &effort}
		},
		Alive: func(pid int) bool { return pid == 4242 },
		Now:   func() time.Time { return now },
	}
	got, err := r.Get(transcript, "sess-abcdef12", nil)
	if err != nil || got == nil {
		t.Fatalf("Get: %v %v", got, err)
	}
	want := `{"aliases":{"opus":"glm-4.6"},"configured":["kimi-k2","glm-4.5-air"],"default":"glm-4.6","start":"glm-4.6","effort":"max"}`
	if s := jsonx.MarshalString(got.JS()); s != want {
		t.Fatalf("got %s\nwant %s", s, want)
	}
	// Within ten seconds the session is not looked at again; after, the
	// process is still read only once.
	now = now.Add(5 * time.Second)
	if _, err := r.Get(transcript, "sess-abcdef12", nil); err != nil || reads != 1 {
		t.Fatalf("cached read: reads=%d err=%v", reads, err)
	}
	now = now.Add(10 * time.Second)
	if _, err := r.Get(transcript, "sess-abcdef12", nil); err != nil || reads != 1 {
		t.Fatalf("pid memo: reads=%d err=%v", reads, err)
	}

	// After /clear: another session id, found by the one Claude in its folder.
	cwd := project
	got, err = r.Get(transcript, "sess-cleared1", &cwd)
	if err != nil || got == nil || got.Default == nil || *got.Default != "glm-4.6" {
		t.Fatalf("by folder: %+v %v", got, err)
	}
}

func TestModelReaderNoProcess(t *testing.T) {
	_, _, transcript := modelFixture(t)
	r := &ModelReader{
		ReadProc: func(int) *Process { t.Error("read a dead process"); return nil },
		Alive:    func(int) bool { return false },
		Now:      time.Now,
	}
	got, err := r.Get(transcript, "sess-abcdef12", nil)
	if err != nil || got == nil {
		t.Fatalf("Get: %v %v", got, err)
	}
	// No project folder known: the user's settings only.
	if s := jsonx.MarshalString(got.JS()); s != `{"aliases":{"opus":"glm-4.6"},"configured":[],"default":null,"start":null,"effort":null}` {
		t.Fatalf("got %s", s)
	}
	// A file outside <config>/projects has no config.
	if got, err := r.Get(filepath.Join(t.TempDir(), "x.jsonl"), "s2", nil); err != nil || got != nil {
		t.Fatalf("outside projects: %v %v", got, err)
	}
}

func TestLiveSessions(t *testing.T) {
	config, project, _ := modelFixture(t)
	got := LiveSessions([]string{config, config}, func(pid int) bool { return pid != 9 })
	if len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
	for _, s := range got {
		if s.Cwd != SamePath(project) {
			t.Errorf("cwd %q, want %q (trailing slash dropped)", s.Cwd, project)
		}
	}
	if got := LiveSessions([]string{config}, func(pid int) bool { return false }); len(got) != 0 {
		t.Fatalf("dead: %+v", got)
	}
}

func TestSamePath(t *testing.T) {
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err == nil {
		if got := SamePath(link + string(filepath.Separator)); got != SamePath(dir) {
			t.Errorf("link: %q vs %q", got, SamePath(dir))
		}
	}
	if got := SamePath(dir + "/"); got != SamePath(dir) {
		t.Errorf("trailing slash: %q", got)
	}
	if SamePath("") != "" {
		t.Error("empty")
	}
}

func TestSubagentJS(t *testing.T) {
	s := &Subagent{AgentType: undef, Description: "d", Finished: true}
	if got := jsonx.MarshalString(s.JS()); got != `{"description":"d","finished":true}` {
		t.Fatalf("got %s", got)
	}
}

func TestSettleUsesNow(t *testing.T) {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	session := filepath.Join(root, "s.jsonl")
	writeFile(t, filepath.Join(root, "s", "subagents", "agent-a.meta.json"), `{"toolUseId":"t1"}`)
	writeFile(t, filepath.Join(root, "s", "subagents", "agent-a.jsonl"), "")
	item := func() *Item {
		return &Item{ID: "x", Kind: "tool", Tool: newTool("id", "t1", "background", true, "done", false)}
	}
	if got, _ := SettleBackgroundSubagents(session, []*Item{item()}, time.Now()); len(got) != 0 {
		t.Fatalf("fresh settled: %d", len(got))
	}
	if got, _ := SettleBackgroundSubagents(session, []*Item{item()}, time.Now().Add(31*time.Minute)); len(got) != 1 || !got[0].Tool.Done() {
		t.Fatalf("stale not settled: %v", got)
	}
}

func TestSettleLaunchGracePreventsPrematureDone(t *testing.T) {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	session := filepath.Join(root, "s.jsonl")
	now := time.Date(2026, 12, 15, 1, 0, 10, 0, time.UTC)
	freshTime := now.Add(-2 * time.Second).Format(time.RFC3339Nano)
	oldTime := now.Add(-60 * time.Second).Format(time.RFC3339Nano)

	// Freshly launched background subagent without .meta.json yet must stay running.
	freshNoMeta := &Item{ID: "a1", Kind: "tool", Time: freshTime, Tool: newTool("id", "t_fresh", "background", true, "done", false)}
	if got, _ := SettleBackgroundSubagents(session, []*Item{freshNoMeta}, now); len(got) != 0 || freshNoMeta.Tool.Done() {
		t.Fatalf("fresh no-meta subagent settled prematurely: %v", got)
	}

	// Same when .meta.json exists (not finished) but .jsonl has not been created yet.
	writeFile(t, filepath.Join(root, "s", "subagents", "agent-b.meta.json"), `{"toolUseId":"t_fresh"}`)
	if got, _ := SettleBackgroundSubagents(session, []*Item{freshNoMeta}, now); len(got) != 0 || freshNoMeta.Tool.Done() {
		t.Fatalf("fresh no-jsonl subagent settled prematurely: %v", got)
	}

	// Once .meta.json explicitly marks finished=true, settle immediately even within grace.
	writeFile(t, filepath.Join(root, "s", "subagents", "agent-b.meta.json"), `{"toolUseId":"t_fresh","finished":true}`)
	if got, _ := SettleBackgroundSubagents(session, []*Item{freshNoMeta}, now); len(got) != 1 || !freshNoMeta.Tool.Done() {
		t.Fatalf("explicitly finished subagent did not settle: %v", got)
	}

	// Past grace without meta still settles so orphaned/old runs don't spin forever.
	oldNoMeta := &Item{ID: "a2", Kind: "tool", Time: oldTime, Tool: newTool("id", "t_old", "background", true, "done", false)}
	if got, _ := SettleBackgroundSubagents(session, []*Item{oldNoMeta}, now); len(got) != 1 || !oldNoMeta.Tool.Done() {
		t.Fatalf("old no-meta subagent did not settle: %v", got)
	}
}
