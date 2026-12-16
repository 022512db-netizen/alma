package snapshots

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/store"
)

func runTestGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
}

func initTestRepo(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, dir, "init")
	runTestGit(t, dir, "config", "core.excludesFile", filepath.Join(dir, ".no-global-excludes"))
	write(t, dir, "a.txt", "hello")
}

func TestIgnoreModeParsingAndPatterns(t *testing.T) {
	cases := []struct {
		raw  string
		want IgnoreMode
	}{
		{"", IgnoreModeExclude},
		{"{}", IgnoreModeExclude},
		{`{"git":{"snapshotIgnoreMode":"unknown"}}`, IgnoreModeExclude},
		{`{"git":{"snapshotIgnoreMode":"exclude"}}`, IgnoreModeExclude},
		{`{"git":{"snapshotIgnoreMode":"gitignore"}}`, IgnoreModeGitignore},
		{`{"git":{"snapshotIgnoreMode":"off"}}`, IgnoreModeOff},
	}
	for _, c := range cases {
		if got := IgnoreModeFromSettingsJSON(c.raw); got != c.want {
			t.Errorf("IgnoreModeFromSettingsJSON(%q) = %q, want %q", c.raw, got, c.want)
		}
	}

	for _, pat := range []string{
		".alma-snapshots", ".alma-snapshots/", "/.alma-snapshots", "/.alma-snapshots/",
		".alma-snapshots/*", "/.alma-snapshots/*", ".alma-snapshots/**", "/.alma-snapshots/**",
		"**/.alma-snapshots", "**/.alma-snapshots/", "**/.alma-snapshots/**",
	} {
		if !HasSnapshotIgnoreEntry("foo\n" + pat + "\n") {
			t.Errorf("expected %q to match HasSnapshotIgnoreEntry", pat)
		}
	}
	if HasSnapshotIgnoreEntry("# .alma-snapshots\n!.alma-snapshots\nfoo\n") {
		t.Error("commented/negated entries must not match")
	}
}

func TestEnsureGitignoreNonGitDir(t *testing.T) {
	defer SetIgnoreModeReader(nil)
	SetIgnoreModeReader(func() IgnoreMode { return IgnoreModeExclude })

	dir := filepath.Join(t.TempDir(), "plain")
	write(t, dir, "a.txt", "hello")
	if _, err := Get(dir).Create("plain-default"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".gitignore")); !os.IsNotExist(err) {
		t.Fatalf("non-git dir got .gitignore: %v", err)
	}

	// Even in explicit gitignore mode, a non-git dir stays untouched.
	SetIgnoreModeReader(func() IgnoreMode { return IgnoreModeGitignore })
	dir2 := filepath.Join(t.TempDir(), "plain2")
	write(t, dir2, "a.txt", "hello")
	write(t, dir2, ".gitignore", "existing")
	if _, err := Get(dir2).Create("plain-gitignore"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir2, ".gitignore")); string(b) != "existing" {
		t.Fatalf(".gitignore = %q, want existing", b)
	}
}

func TestEnsureGitignoreDefaultExcludeMode(t *testing.T) {
	defer SetIgnoreModeReader(nil)
	SetIgnoreModeReader(func() IgnoreMode { return IgnoreModeExclude })

	repo := filepath.Join(t.TempDir(), "repo-exclude")
	initTestRepo(t, repo)
	write(t, repo, ".gitignore", "node_modules/\n")

	if _, err := Get(repo).Create("first"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(repo, ".gitignore")); string(b) != "node_modules/\n" {
		t.Fatalf(".gitignore mutated: %q", b)
	}
	exclude, err := os.ReadFile(filepath.Join(repo, ".git", "info", "exclude"))
	if err != nil {
		t.Fatal(err)
	}
	if !HasSnapshotIgnoreEntry(string(exclude)) {
		t.Fatalf(".git/info/exclude missing .alma-snapshots: %q", exclude)
	}
}

func TestEnsureGitignoreEquivalentPatterns(t *testing.T) {
	defer SetIgnoreModeReader(nil)
	for _, pat := range []string{"/.alma-snapshots", ".alma-snapshots/**", ".alma-snapshots/*", ".alma-snapshots/"} {
		repo := filepath.Join(t.TempDir(), "repo-equiv")
		initTestRepo(t, repo)
		write(t, repo, ".gitignore", pat+"\n")

		SetIgnoreModeReader(func() IgnoreMode { return IgnoreModeExclude })
		if _, err := Get(repo).Create("exclude"); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(filepath.Join(repo, ".git", "info", "exclude")); strings.Contains(string(b), ".alma-snapshots") {
			t.Fatalf("pattern %q: wrote to info/exclude: %q", pat, b)
		}

		// Reset service to run initialize again under gitignore mode
		regMu.Lock()
		delete(registry, repo)
		regMu.Unlock()
		SetIgnoreModeReader(func() IgnoreMode { return IgnoreModeGitignore })
		if _, err := Get(repo).Create("gitignore"); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(filepath.Join(repo, ".gitignore")); string(b) != pat+"\n" {
			t.Fatalf("pattern %q: duplicated in .gitignore: %q", pat, b)
		}
	}
}

func TestEnsureGitignoreInfoExcludeAndGlobalExcludes(t *testing.T) {
	defer SetIgnoreModeReader(nil)

	repoInfo := filepath.Join(t.TempDir(), "repo-info")
	initTestRepo(t, repoInfo)
	write(t, repoInfo, ".git/info/exclude", "/.alma-snapshots/\n")
	SetIgnoreModeReader(func() IgnoreMode { return IgnoreModeGitignore })
	if _, err := Get(repoInfo).Create("info-already"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repoInfo, ".gitignore")); !os.IsNotExist(err) {
		t.Fatalf("wrote .gitignore despite info/exclude: %v", err)
	}

	tmp := t.TempDir()
	repoGlobal := filepath.Join(tmp, "repo-global")
	initTestRepo(t, repoGlobal)
	globalExcludes := filepath.Join(tmp, "global-excludes")
	if err := os.WriteFile(globalExcludes, []byte(".alma-snapshots/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, repoGlobal, "config", "core.excludesFile", globalExcludes)

	SetIgnoreModeReader(func() IgnoreMode { return IgnoreModeExclude })
	if _, err := Get(repoGlobal).Create("global-exclude"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(repoGlobal, ".git", "info", "exclude")); strings.Contains(string(b), ".alma-snapshots") {
		t.Fatalf("wrote info/exclude despite global excludes: %q", b)
	}

	regMu.Lock()
	delete(registry, repoGlobal)
	regMu.Unlock()
	SetIgnoreModeReader(func() IgnoreMode { return IgnoreModeGitignore })
	if _, err := Get(repoGlobal).Create("global-gitignore"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repoGlobal, ".gitignore")); !os.IsNotExist(err) {
		t.Fatalf("wrote .gitignore despite global excludes: %v", err)
	}
}

func TestEnsureGitignoreWorktree(t *testing.T) {
	defer SetIgnoreModeReader(nil)
	SetIgnoreModeReader(func() IgnoreMode { return IgnoreModeExclude })

	tmp := t.TempDir()
	mainRepo := filepath.Join(tmp, "main-repo")
	initTestRepo(t, mainRepo)
	runTestGit(t, mainRepo, "add", "a.txt")
	runTestGit(t, mainRepo, "commit", "-m", "init")

	wt := filepath.Join(tmp, "wt-branch")
	runTestGit(t, mainRepo, "worktree", "add", "-b", "feat", wt)

	st, err := os.Stat(filepath.Join(wt, ".git"))
	if err != nil || !st.Mode().IsRegular() {
		t.Fatalf("expected worktree .git file, got %v %v", st, err)
	}

	if _, err := Get(wt).Create("wt-first"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(wt, ".gitignore")); !os.IsNotExist(err) {
		t.Fatalf("worktree got .gitignore: %v", err)
	}
	commonExclude, err := os.ReadFile(filepath.Join(mainRepo, ".git", "info", "exclude"))
	if err != nil {
		t.Fatal(err)
	}
	if !HasSnapshotIgnoreEntry(string(commonExclude)) {
		t.Fatalf("common .git/info/exclude missing .alma-snapshots: %q", commonExclude)
	}
}

func TestEnsureGitignoreExplicitGitignoreAndOffModes(t *testing.T) {
	defer SetIgnoreModeReader(nil)

	repoGI := filepath.Join(t.TempDir(), "repo-gi")
	initTestRepo(t, repoGI)
	write(t, repoGI, ".gitignore", "foo")
	SetIgnoreModeReader(func() IgnoreMode { return IgnoreModeGitignore })
	if _, err := Get(repoGI).Create("gi"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(repoGI, ".gitignore")); string(b) != "foo\n.alma-snapshots\n" {
		t.Fatalf(".gitignore = %q", b)
	}

	repoOff := filepath.Join(t.TempDir(), "repo-off")
	initTestRepo(t, repoOff)
	SetIgnoreModeReader(func() IgnoreMode { return IgnoreModeOff })
	if _, err := Get(repoOff).Create("off"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repoOff, ".gitignore")); !os.IsNotExist(err) {
		t.Fatalf("off mode wrote .gitignore: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(repoOff, ".git", "info", "exclude")); strings.Contains(string(b), ".alma-snapshots") {
		t.Fatalf("off mode wrote info/exclude: %q", b)
	}
}

func TestReadIgnoreModeFromStore(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("ALMA_DATA_DIR", dataDir)
	SetIgnoreModeReader(nil)

	// Missing DB defaults to exclude
	if got := readIgnoreMode(); got != IgnoreModeExclude {
		t.Fatalf("missing DB = %q, want exclude", got)
	}

	db, err := store.Open(filepath.Join(dataDir, store.DBFile))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE app_settings (id TEXT PRIMARY KEY, settings_data TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO app_settings VALUES ('default', '{"git":{"snapshotIgnoreMode":"gitignore"}}')`); err != nil {
		t.Fatal(err)
	}
	if got := readIgnoreMode(); got != IgnoreModeGitignore {
		t.Fatalf("stored gitignore = %q, want gitignore", got)
	}
	if _, err := db.Exec(`UPDATE app_settings SET settings_data = '{"git":{"snapshotIgnoreMode":"off"}}' WHERE id = 'default'`); err != nil {
		t.Fatal(err)
	}
	if got := readIgnoreMode(); got != IgnoreModeOff {
		t.Fatalf("stored off = %q, want off", got)
	}
}
