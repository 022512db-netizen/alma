package board

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// electron/board/issues.test.ts checks the same vectors.
func TestIssueSharedVectors(t *testing.T) {
	eq(t, IssueSig("Fix login", "It breaks on Safari"), "de04b9376a804ca7")
	eq(t, IssueSig("", ""), "01ba4719c80b6fe9")
	eq(t, IssueSig("中文", "x"), "7aa95e7b2e61ecd3")
	eq(t, IssueCardID("b_abc123", "github.com/acme/app#12"), "c_ozq7eq")
	eq(t, IssueCardID("b_x", "gitea.example.com:3000/team/tool#1"), "c_kjk3ec")
	eq(t, IssueKey("GitHub.com", "Acme/App", 12), "github.com/acme/app#12")

	for _, c := range [][3]string{
		{"git@github.com:acme/app.git", "github.com", "acme/app"},
		{"https://github.com/acme/app", "github.com", "acme/app"},
		{"https://user@GitHub.com/acme/app.git/", "github.com", "acme/app"},
		{"ssh://git@gitea.example.com:2222/team/tool.git", "gitea.example.com", "team/tool"},
		{"https://gitea.example.com:3000/team/tool.git", "gitea.example.com:3000", "team/tool"},
		{"http://git.local/sub/group/repo", "git.local", "group/repo"},
		{"git://codeberg.org/a/b.git", "codeberg.org", "a/b"},
		{"ghe.corp.com:org/repo", "ghe.corp.com", "org/repo"},
	} {
		host, repo, ok := ParseRemoteURL(c[0])
		if !ok || host != c[1] || repo != c[2] {
			t.Errorf("%s: %q %q %v", c[0], host, repo, ok)
		}
	}
	for _, url := range []string{"C:/code/app", "/srv/git/app.git", "file:///srv/app.git", "https://github.com/only", "", "not a url"} {
		if host, repo, ok := ParseRemoteURL(url); ok {
			t.Errorf("%q read as %q %q", url, host, repo)
		}
	}
}

func writeFile(t *testing.T, file, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
}

func gitRepo(t *testing.T, dir, config string) {
	t.Helper()
	writeFile(t, filepath.Join(dir, ".git", "config"), config)
}

func TestIssueRepoOfFolder(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	got := ConfigRemotes("[core]\n\tbare = false\n[remote \"origin\"]\n\turl = git@github.com:me/app.git\n[remote \"upstream\"]\n\turl = https://github.com/acme/app\n")
	if !reflect.DeepEqual(got, [][2]string{{"origin", "git@github.com:me/app.git"}, {"upstream", "https://github.com/acme/app"}}) {
		t.Fatal(got)
	}

	t.Run("prefers upstream, then origin", func(t *testing.T) {
		dir := filepath.Join(root, "app")
		gitRepo(t, dir, "[remote \"origin\"]\n\turl = git@github.com:me/app.git\n[remote \"upstream\"]\n\turl = https://github.com/acme/app\n")
		deep := filepath.Join(dir, "src", "deep")
		if err := os.MkdirAll(deep, 0o777); err != nil {
			t.Fatal(err)
		}
		host, repo, ok := GitRemote(deep)
		if !ok || host != "github.com" || repo != "acme/app" {
			t.Fatal(host, repo, ok)
		}
	})

	t.Run("follows a worktree to its main checkout's config", func(t *testing.T) {
		main := filepath.Join(root, "main")
		gitRepo(t, main, "[remote \"origin\"]\n\turl = git@github.com:acme/app.git\n")
		gitDir := filepath.Join(main, ".git", "worktrees", "wt")
		writeFile(t, filepath.Join(gitDir, "commondir"), "../..\n")
		wt := filepath.Join(root, "wt")
		writeFile(t, filepath.Join(wt, ".git"), "gitdir: "+gitDir+"\n")
		host, repo, ok := GitRemote(wt)
		if !ok || host != "github.com" || repo != "acme/app" {
			t.Fatal(host, repo, ok)
		}
	})

	t.Run("knows GitHub, Enterprise hosts gh is logged in to, and Gitea hosts", func(t *testing.T) {
		home := filepath.Join(root, "home")
		env := func(kv ...string) CLIEnv {
			m := map[string]string{}
			for i := 0; i < len(kv); i += 2 {
				m[kv[i]] = kv[i+1]
			}
			return CLIEnv{Env: func(k string) string { return m[k] }, Home: home, Platform: "linux"}
		}
		e := env()
		eq(t, ProviderOf("github.com", e), "github")
		eq(t, ProviderOf("git.corp.com", e), "")
		eq(t, ProviderOf("gitea.corp.com", e), "gitea")
		eq(t, ProviderOf("codeberg.org", e), "gitea")
		eq(t, ProviderOf("github.corp.com", e), "github")
		writeFile(t, filepath.Join(home, ".config", "gh", "hosts.yml"), "git.corp.com:\n    user: me\n")
		eq(t, ProviderOf("git.corp.com", e), "github")
		// A host named inside another is not it.
		eq(t, ProviderOf("corp.com", e), "")
		cfg := filepath.Join(root, "gtcfg")
		writeFile(t, filepath.Join(cfg, "hosts.yml"), "hosts:\n  code.team.dev:\n    user: me\n")
		eq(t, ProviderOf("code.team.dev", env("GITEA_CLI_CONFIG_DIR", cfg)), "gitea")
		writeFile(t, filepath.Join(home, ".config", "tea", "config.yml"), "logins:\n  - name: t\n    url: https://tea.team.dev\n")
		eq(t, ProviderOf("tea.team.dev", e), "gitea")
		dir := filepath.Join(root, "tool")
		gitRepo(t, dir, "[remote \"origin\"]\n\turl = ssh://git@tea.team.dev:2222/team/tool.git\n")
		r, ok := IssueRemoteOf(dir, e)
		if !ok || r != (IssueRemote{Provider: "gitea", Host: "tea.team.dev", Repo: "team/tool"}) {
			t.Fatal(r, ok)
		}
		if r, ok := IssueRemoteOf(root, e); ok {
			t.Fatal("no repo:", r)
		}
	})
}

func parseJSON(t *testing.T, text string) any {
	t.Helper()
	v, err := jsonx.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestIssueProjectFileFields(t *testing.T) {
	s := IssueSyncFrom(parseJSON(t, `{"provider":"github","host":"GitHub.com","repo":"acme/app","label":" alma ","close":true,"skip":[9,3,3,-1,2.5,"x"]}`))
	eq(t, jsonx.MarshalString(s.json()), `{"provider":"github","host":"github.com","repo":"acme/app","label":"alma","skip":[3,9]}`)
	s = IssueSyncFrom(parseJSON(t, `{"provider":"gitea","host":"h","repo":"a/b","close":false}`))
	eq(t, jsonx.MarshalString(s.json()), `{"provider":"gitea","host":"h","repo":"a/b","close":false}`)
	if IssueSyncFrom(parseJSON(t, `{"provider":"gitlab","host":"h","repo":"a/b"}`)) != nil {
		t.Fatal("gitlab taken")
	}
	if IssueSyncFrom(parseJSON(t, `{"provider":"github","host":"h","repo":"a/b/c"}`)) != nil {
		t.Fatal("a/b/c taken")
	}
	r := IssueRefFrom(parseJSON(t, `{"provider":"github","host":"github.com","repo":"acme/app","number":4,"url":"u","sig":"s","closed":false}`))
	eq(t, jsonx.MarshalString(r.json()), `{"provider":"github","host":"github.com","repo":"acme/app","number":4,"url":"u","sig":"s"}`)
	if IssueRefFrom(parseJSON(t, `{"provider":"github","host":"github.com","repo":"acme/app","number":0}`)) != nil {
		t.Fatal("number 0 taken")
	}
}

func TestIssueSummary(t *testing.T) {
	eq(t, IssueSummary("Ship", nil), `Done in Alma (board "Ship").`)
	reply := "  Fixed it in https://github.com/acme/app/pull/77 today. "
	eq(t, IssueSummary("Ship", &reply), "Done in Alma (board \"Ship\").\n\nFixed it in https://github.com/acme/app/pull/77 today.\n\nPR: https://github.com/acme/app/pull/77")
	long := strings.Repeat("x", 5000)
	got := IssueSummary("S", &long)
	if len16(got) >= 1100 || !strings.HasSuffix(got, "…") {
		t.Fatal(len16(got), got[len(got)-10:])
	}
}

type cliCall []string

type fakeCLI struct {
	mu     sync.Mutex
	calls  []cliCall
	answer func(cmd string, args []string) CLIResult
}

func (f *fakeCLI) run(_ context.Context, cmd string, args []string, _ string) CLIResult {
	f.mu.Lock()
	f.calls = append(f.calls, append(cliCall{cmd}, args...))
	answer := f.answer
	f.mu.Unlock()
	return answer(cmd, args)
}

func newFakeCLI(answer func(cmd string, args []string) CLIResult) (*fakeCLI, *IssueCLI) {
	f := &fakeCLI{answer: answer}
	return f, NewIssueCLI(f.run)
}

func okCLI(stdout string) CLIResult { return CLIResult{Stdout: stdout} }

func eqCall(t *testing.T, got cliCall, want ...string) {
	t.Helper()
	if !reflect.DeepEqual([]string(got), want) {
		t.Fatalf("called %q, want %q", got, want)
	}
}

func TestIssueCLI(t *testing.T) {
	ctx := context.Background()
	gh := IssueRemote{Provider: "github", Host: "github.com", Repo: "acme/app"}
	ghe := IssueRemote{Provider: "github", Host: "ghe.corp.com", Repo: "acme/app"}
	gitea := IssueRemote{Provider: "gitea", Host: "gitea.team.dev", Repo: "team/tool"}

	t.Run("lists with gh, on github.com and Enterprise", func(t *testing.T) {
		f, cli := newFakeCLI(func(string, []string) CLIResult {
			return okCLI(`[{"number":3,"title":"T","body":"B","url":"https://github.com/acme/app/issues/3","state":"OPEN"}]`)
		})
		got, e := cli.List(ctx, gh, "open", "alma", "")
		if e != "" || !reflect.DeepEqual(got, []RemoteIssue{{Number: 3, Title: "T", Body: "B", URL: "https://github.com/acme/app/issues/3", Open: true}}) {
			t.Fatal(got, e)
		}
		eqCall(t, f.calls[0], "gh", "issue", "list", "--repo", "acme/app", "--state", "open", "--limit", "100", "--json", "number,title,body,url,state", "--label", "alma")
		cli.List(ctx, ghe, "open", "", "")
		eqCall(t, f.calls[1][:5], "gh", "issue", "list", "--repo", "ghe.corp.com/acme/app")
	})

	t.Run("uses gt when it is Gitea's, else tea", func(t *testing.T) {
		gt, cli := newFakeCLI(func(_ string, args []string) CLIResult {
			if args[1] == "--help" {
				return okCLI("Work with Gitea issues")
			}
			return okCLI("[]")
		})
		cli.List(ctx, gitea, "open", "", "")
		cli.List(ctx, gitea, "open", "", "")
		var cmds []string
		for _, c := range gt.calls {
			cmds = append(cmds, c[0])
		}
		eqList(t, cmds, "gt", "gt", "gt")
		eqCall(t, gt.calls[1][:5], "gt", "issue", "list", "--repo", "gitea.team.dev/team/tool")

		// Graphite's gt is not it.
		tea, cli := newFakeCLI(func(cmd string, _ []string) CLIResult {
			if cmd == "gt" {
				return okCLI("Graphite stacks")
			}
			return okCLI(`[{"index":"5","title":"T","body":"","state":"open","url":"https://gitea.team.dev/team/tool/issues/5"}]`)
		})
		got, e := cli.List(ctx, gitea, "open", "x", "")
		if e != "" || !reflect.DeepEqual(got, []RemoteIssue{{Number: 5, Title: "T", URL: "https://gitea.team.dev/team/tool/issues/5", Open: true}}) {
			t.Fatal(got, e)
		}
		eqCall(t, tea.calls[1], "tea", "issues", "list", "--repo", "team/tool", "--state", "open", "--limit", "100", "--fields", "index,title,body,state,url", "--output", "json", "--labels", "x")
	})

	t.Run("says what to run when the CLI is missing or logged out", func(t *testing.T) {
		_, missing := newFakeCLI(func(string, []string) CLIResult { return CLIResult{Code: -1, Missing: true} })
		_, e := missing.List(ctx, gh, "open", "", "")
		if !strings.Contains(e, "gh auth login") || !strings.Contains(e, "https://cli.github.com") {
			t.Fatal(e)
		}
		_, e = missing.List(ctx, gitea, "open", "", "")
		if !strings.Contains(e, "gt auth login --host https://gitea.team.dev") {
			t.Fatal(e)
		}
		_, out := newFakeCLI(func(string, []string) CLIResult {
			return CLIResult{Code: 4, Stderr: "To get started with GitHub CLI, please run:  gh auth login"}
		})
		_, e = out.List(ctx, ghe, "open", "", "")
		eq(t, e, "`gh` is not logged in to ghe.corp.com: run `gh auth login --hostname ghe.corp.com`")
		eq(t, CLIProblem("tea", "g.dev", "issues list", CLIResult{Code: 1, Stderr: "Error: no login found"}), "`tea` has no login for g.dev: run `tea login add --url https://g.dev`")
		if e := CLIProblem("gh", "github.com", "issue list", CLIResult{Code: 1, Stderr: "API rate limit exceeded"}); !strings.Contains(e, "rate limit") {
			t.Fatal(e)
		}
		eq(t, CLIProblem("gh", "github.com", "issue list", CLIResult{Code: 1, Stderr: "boom\nmore"}), "`gh issue list` failed: boom")
	})

	t.Run("closes with a comment, and takes an issue already closed as closed", func(t *testing.T) {
		f, cli := newFakeCLI(func(string, []string) CLIResult { return okCLI("") })
		eq(t, cli.Close(ctx, gh, 7, "Done.", ""), "")
		eqCall(t, f.calls[0], "gh", "issue", "close", "7", "--repo", "acme/app", "--comment", "Done.")
		_, already := newFakeCLI(func(string, []string) CLIResult {
			return CLIResult{Code: 1, Stderr: "! Issue #7 (x) is already closed"}
		})
		eq(t, already.Close(ctx, gh, 7, "Done.", ""), "")

		tea, cli := newFakeCLI(func(cmd string, _ []string) CLIResult {
			if cmd == "gt" {
				return CLIResult{Code: -1, Missing: true}
			}
			return okCLI("")
		})
		eq(t, cli.Close(ctx, gitea, 2, "Done.", ""), "")
		eqCall(t, tea.calls[1], "tea", "comment", "2", "Done.", "--repo", "team/tool")
		eqCall(t, tea.calls[2], "tea", "issues", "close", "2", "--repo", "team/tool")
	})

	t.Run("opens an issue and reads its number", func(t *testing.T) {
		f, cli := newFakeCLI(func(string, []string) CLIResult { return okCLI("https://github.com/acme/app/issues/41\n") })
		n, url, e := cli.Create(ctx, gh, "T", "B", "alma", "")
		if n != 41 || url != "https://github.com/acme/app/issues/41" || e != "" {
			t.Fatal(n, url, e)
		}
		eqCall(t, f.calls[0], "gh", "issue", "create", "--repo", "acme/app", "--title", "T", "--body", "B", "--label", "alma")
	})

	t.Run("looks up issues missing from the open list, skipping one that is gone", func(t *testing.T) {
		_, cli := newFakeCLI(func(_ string, args []string) CLIResult {
			if args[2] == "1" {
				return CLIResult{Code: 1, Stderr: "GraphQL: Could not resolve to an issue"}
			}
			raw, _ := json.Marshal(map[string]any{"number": 2, "title": "t", "body": "", "url": "u", "state": "CLOSED"})
			return okCLI(string(raw))
		})
		got, e := cli.Check(ctx, gh, []int{1, 2}, "")
		if e != "" || !reflect.DeepEqual(got, []RemoteIssue{{Number: 2, Title: "t", URL: "u"}}) {
			t.Fatal(got, e)
		}
	})
}
