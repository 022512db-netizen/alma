package app

import (
	"reflect"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func hdwTool(name string, input map[string]any) herdr.ChatItem {
	return herdr.ChatItem{ID: name, Kind: herdr.KindTool, Tool: &herdr.ToolCall{ID: name, Name: name, Input: input, Done: true, HasResult: true}}
}

func TestHdwBashMoves(t *testing.T) {
	got := hdwBashMoves(`git worktree add -b fix ../alma-fix origin/main && cd ../alma-fix && pnpm test`, "/code/alma", "/Users/me")
	want := []hdwMove{{dir: "/code/alma-fix", added: true}, {dir: "/code/alma-fix"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("worktree + cd: %+v", got)
	}
	got = hdwBashMoves("cd ~/dev/wt/x; git -C \"/code/other repo\" status\ngit status", "/code/alma", "/Users/me")
	want = []hdwMove{{dir: "/Users/me/dev/wt/x"}, {dir: "/code/other repo"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("cd ~ and git -C: %+v", got)
	}
	if got := hdwBashMoves(`cd "$WT" && ls`, "/code/alma", "/Users/me"); len(got) != 0 {
		t.Fatalf("a variable is not followed: %+v", got)
	}
	got = hdwBashMoves(`git -C /code/alma worktree add --detach /tmp/wt-a`, "/x", "/Users/me")
	want = []hdwMove{{dir: "/code/alma"}, {dir: "/tmp/wt-a", added: true}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("-C then add: %+v", got)
	}
}

func TestArtHdWorkDir(t *testing.T) {
	home := "/Users/me"
	pane := "/code/alma"
	trees := []string{"/code/alma", "/code/alma/.claude/worktrees/feat", "/Users/me/dev/wt/alma-old"}
	if got := artHdWorkDir(nil, pane, "", home, trees); got != pane {
		t.Fatalf("nothing done: %q", got)
	}
	// Claude Code's EnterWorktree moves the session.
	if got := artHdWorkDir(nil, pane, "/code/alma/.claude/worktrees/feat", home, trees); got != "/code/alma/.claude/worktrees/feat" {
		t.Fatalf("session moved: %q", got)
	}
	// A worktree the chat made, then went into.
	items := []herdr.ChatItem{
		hdwTool("Bash", map[string]any{"command": "git worktree add ../alma-fix -b fix"}),
		hdwTool("Edit", map[string]any{"file_path": "/code/alma-fix/src/a.ts"}),
	}
	if got := artHdWorkDir(items, pane, pane, home, trees); got != "/code/alma-fix" {
		t.Fatalf("made and edited there: %q", got)
	}
	// An edit in one of the project's worktrees, deep inside it; a plan
	// file and /tmp after it leave the dock where it is.
	items = []herdr.ChatItem{
		hdwTool("Write", map[string]any{"file_path": "/code/alma/.claude/worktrees/feat/pkg/x/y.go"}),
		hdwTool("Write", map[string]any{"file_path": "/Users/me/.claude/plans/p.md"}),
		hdwTool("Bash", map[string]any{"command": "cd /tmp && ls"}),
	}
	if got := artHdWorkDir(items, pane, "", home, trees); got != "/code/alma/.claude/worktrees/feat" {
		t.Fatalf("existing worktree: %q", got)
	}
	// Back in the pane's own folder: the pane's folder, a subfolder of the repository included.
	items = append(items, hdwTool("Edit", map[string]any{"file_path": "/code/alma/README.md"}))
	if got := artHdWorkDir(items, pane, "", home, trees); got != pane {
		t.Fatalf("back home: %q", got)
	}
	items = append(items, hdwTool("Bash", map[string]any{"command": "cd ~/dev/wt/alma-old && git status"}))
	if got := artHdWorkDir(items, "/code/alma/desktop-native", "", home, trees); got != "/Users/me/dev/wt/alma-old" {
		t.Fatalf("cd into a worktree: %q", got)
	}
	// A failed call doesn't count; relative paths are the current folder's.
	failed := hdwTool("Edit", map[string]any{"file_path": "/code/alma-fix/a"})
	failed.Tool.IsError = true
	items = []herdr.ChatItem{failed, hdwTool("Write", map[string]any{"file_path": "/code/alma-fix/b"})}
	if got := artHdWorkDir(items, pane, "", home, trees); got != pane {
		t.Fatalf("unknown folder: %q", got)
	}
}
