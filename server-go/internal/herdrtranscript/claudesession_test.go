package herdrtranscript

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestClaudeSessionGolden runs testdata/claudesession-cases.json and
// compares each line to testdata/claudesession-golden.jsonl, which
// electron/herdr/claudesession.golden.test.ts writes from the TypeScript
// (HERDR_GOLDEN_UPDATE=1).
func TestClaudeSessionGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/claudesession-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonx.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	cases, _ := get(doc, "cases").([]any)
	goldenRaw, err := os.ReadFile("testdata/claudesession-golden.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	golden := strings.Split(strings.TrimSuffix(string(goldenRaw), "\n"), "\n")
	if len(golden) != len(cases) {
		t.Fatalf("golden has %d lines, cases %d", len(golden), len(cases))
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home, _ := os.UserHomeDir()
	esc := func(s string) string { return strings.Trim(jsonx.MarshalString(s), `"`) }
	for i, raw := range cases {
		dir := filepath.Join(root, "c"+strconv.Itoa(i))
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		c := csFill(raw, dir, home)
		csLay(t, dir, c)
		line := jsonx.NewObject()
		line.Set("name", get(raw, "name"))
		line.Set("out", csRun(t, dir, c))
		got := strings.ReplaceAll(strings.ReplaceAll(jsonx.MarshalString(line), esc(dir), "@DIR@"), esc(home), "@HOME@")
		if got != golden[i] {
			t.Errorf("case %d:\n go: %s\n ts: %s", i, got, golden[i])
		}
	}
}

func csFill(v any, dir, home string) any {
	switch v := v.(type) {
	case string:
		return strings.ReplaceAll(strings.ReplaceAll(v, "@DIR@", dir), "@HOME@", home)
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = csFill(x, dir, home)
		}
		return out
	case *jsonx.Object:
		if v == nil {
			return v
		}
		out := jsonx.NewObject()
		for _, k := range v.Keys() {
			out.Set(k, csFill(v.Val(k), dir, home))
		}
		return out
	}
	return v
}

func csStr(v any) string { s, _ := v.(string); return s }

func csStrs(v any) []string {
	var out []string
	for _, x := range anyList(v) {
		out = append(out, csStr(x))
	}
	return out
}

func anyList(v any) []any { l, _ := v.([]any); return l }

func csKeys(v any) []string {
	o, _ := v.(*jsonx.Object)
	if o == nil {
		return nil
	}
	return o.Keys()
}

func csLay(t *testing.T, dir string, c any) {
	for _, d := range csStrs(get(c, "mkdirs")) {
		os.MkdirAll(filepath.Join(dir, d), 0o755)
	}
	files := get(c, "files")
	for _, rel := range csKeys(files) {
		p := filepath.Join(dir, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(csStr(get(files, rel))), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	links := get(c, "links")
	for _, rel := range csKeys(links) {
		if err := os.Symlink(csStr(get(links, rel)), filepath.Join(dir, rel)); err != nil {
			t.Fatal(err)
		}
	}
	mtimes := get(c, "mtimes")
	for _, rel := range csKeys(mtimes) {
		s, _ := get(mtimes, rel).(float64)
		at := time.Unix(int64(s), 0)
		if err := os.Chtimes(filepath.Join(dir, rel), at, at); err != nil {
			t.Fatal(err)
		}
	}
}

func csPanes(v any) []UnnamedPane {
	var out []UnnamedPane
	for _, p := range anyList(v) {
		out = append(out, UnnamedPane{
			PaneID:        csStr(get(p, "pane_id")),
			Agent:         csStr(get(p, "agent")),
			Cwd:           csStr(get(p, "cwd")),
			ForegroundCwd: csStr(get(p, "foreground_cwd")),
			Session:       csStr(get(get(p, "agent_session"), "value")),
		})
	}
	return out
}

func csLive(v any) []LiveClaude {
	var out []LiveClaude
	for _, l := range anyList(v) {
		pid, _ := get(l, "pid").(float64)
		out = append(out, LiveClaude{ID: csStr(get(l, "id")), Cwd: csStr(get(l, "cwd")), PID: int(pid)})
	}
	return out
}

func csNamed(list []Named) []any {
	out := []any{}
	for _, n := range list {
		out = append(out, n.JSON())
	}
	return out
}

func csOrNull(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func csPids(v any) []int {
	var out []int
	for _, x := range anyList(v) {
		f, _ := x.(float64)
		out = append(out, int(f))
	}
	return out
}

func csRun(t *testing.T, dir string, c any) any {
	switch csStr(get(c, "op")) {
	case "parse":
		if o := ParseSessionFile(csStr(get(c, "text"))); o != nil {
			return o
		}
		return nil
	case "configDirs":
		return ClaudeConfigDirs(csStr(get(c, "home")), csStrs(get(c, "extra")), csStr(get(c, "envDir")))
	case "live":
		dead := csPids(get(c, "dead"))
		var dirs []string
		for _, d := range csStrs(get(c, "dirs")) {
			dirs = append(dirs, filepath.Join(dir, d))
		}
		out := []any{}
		for _, l := range LiveSessions(dirs, func(pid int) bool {
			for _, d := range dead {
				if d == pid {
					return false
				}
			}
			return true
		}) {
			o := jsonx.NewObject()
			o.Set("id", l.ID)
			o.Set("cwd", l.Cwd)
			o.Set("pid", l.PID)
			out = append(out, o)
		}
		return out
	case "byFolder":
		return csNamed(ClaudeSessionsByFolder(csPanes(get(c, "panes")), csLive(get(c, "live"))))
	case "byPids":
		return csOrNull(ClaudeSessionByPids(csPids(get(c, "pids")), csLive(get(c, "live"))))
	case "report":
		now, _ := get(c, "now").(float64)
		return ClaudeSessionReport(csStr(get(c, "paneId")), csStr(get(c, "sessionId")), now)
	case "jobs":
		out := []any{}
		for _, j := range ClaudeJobs(filepath.Join(dir, "cfg")) {
			out = append(out, j.JSON())
		}
		return out
	case "border":
		return csOrNull(ClaudeBorderTitle(csStr(get(c, "screen"))))
	case "shown":
		var jobs []ClaudeJob
		for _, j := range anyList(get(c, "jobs")) {
			at, _ := get(j, "updatedAt").(float64)
			jobs = append(jobs, ClaudeJob{Short: csStr(get(j, "short")), SessionID: csStr(get(j, "sessionId")), Name: csStr(get(j, "name")), Cwd: csStr(get(j, "cwd")), UpdatedAt: at})
		}
		file := get(c, "file")
		has := func(id string) bool {
			if get(c, "transcripts") == "all" {
				return true
			}
			for _, x := range csStrs(get(c, "transcripts")) {
				if x == id {
					return true
				}
			}
			return false
		}
		return ClaudeShownSession(ShownFile{csStr(get(file, "sessionId")), csStr(get(file, "cwd")), csStr(get(file, "parkedJobId"))}, jobs, csStr(get(c, "title")), has)
	case "valid":
		out := []any{}
		for _, id := range csStrs(get(c, "ids")) {
			out = append(out, ValidSessionID(id))
		}
		return out
	case "findClaude":
		return csOrNull(FindClaudeTranscript(csStr(get(c, "id")), csStr(get(c, "cwd")), csStr(get(c, "home")), csStrs(get(c, "extra")), csStr(get(c, "envDir"))))
	case "findPi":
		return csOrNull(FindPiTranscript(csStr(get(c, "kind")), csStr(get(c, "value")), csStr(get(c, "home"))))
	case "findCodex":
		home, _ := os.UserHomeDir()
		h := csStr(get(c, "home"))
		return csOrNull(FindCodexTranscript(csStr(get(c, "id")), CodexHomes(h, home, "", nil)))
	case "codexHomes":
		home, _ := os.UserHomeDir()
		return CodexHomes(csStr(get(c, "home")), home, csStr(get(c, "codexHome")), nil)
	case "configDirOf":
		out := []any{}
		for _, e := range csStrs(get(c, "envs")) {
			out = append(out, csOrNull(ClaudeConfigDirOf(e)))
		}
		return out
	case "finder":
		var step any
		var asked []string
		var mu sync.Mutex
		f := &ClaudeSessionFinder{Deps: ClaudeSessionFinderDeps{
			ConfigDirs: func(context.Context) []string { return []string{filepath.Join(dir, "cfg")} },
			PaneProcesses: func(_ context.Context, paneID string) ([]int, error) {
				mu.Lock() // Find asks from goroutines
				asked = append(asked, paneID)
				mu.Unlock()
				p := get(get(step, "processes"), paneID)
				if p == "throw" {
					return nil, errors.New("gone")
				}
				return csPids(p), nil
			},
			TranscriptWritten: func(id, _ string, _ []string) (float64, bool) {
				at, ok := get(get(step, "written"), id).(float64)
				return at, ok
			},
			Alive: func(pid int) bool {
				for _, d := range csPids(get(step, "dead")) {
					if d == pid {
						return false
					}
				}
				return true
			},
			Now: func() time.Time {
				ms, _ := get(step, "now").(float64)
				return time.UnixMilli(int64(ms))
			},
		}}
		out := []any{}
		for _, s := range anyList(get(c, "steps")) {
			step, asked = s, nil
			write := get(s, "write")
			for _, rel := range csKeys(write) {
				os.WriteFile(filepath.Join(dir, rel), []byte(csStr(get(write, rel))), 0o644)
			}
			found := f.Find(context.Background(), csPanes(get(s, "panes")))
			sort.Strings(asked)
			o := jsonx.NewObject()
			o.Set("found", csNamed(found))
			if asked == nil {
				asked = []string{}
			}
			o.Set("asked", asked)
			out = append(out, o)
		}
		return out
	}
	t.Fatalf("unknown op %v", get(c, "op"))
	return nil
}
