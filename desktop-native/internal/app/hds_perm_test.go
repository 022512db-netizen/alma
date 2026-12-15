package app

import (
	"path/filepath"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func TestHdsPermRememberPerAgentAndPrecedence(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))

	// Nothing saved yet.
	if got := hdsSavedPermMode("omp"); got != "" {
		t.Fatalf("initial omp saved perm = %q, want empty", got)
	}

	// Seed model + effort + recent, then remember permission mode: existing fields survive.
	artPrefSet(hdsLaunchPrefKey("omp"), hdsLaunchPref{
		Model:  "auto/gemini-4-neon",
		Effort: "high",
		Recent: []string{"auto/gemini-4-neon"},
	})
	hdsRememberPermMode("omp", herdr.PermissionModeBypass)

	if got := hdsSavedPermMode("omp"); got != herdr.PermissionModeBypass {
		t.Fatalf("saved omp perm = %q, want bypass", got)
	}
	if got := hdsSavedPermMode("claude"); got != "" {
		t.Fatalf("claude perm should be isolated, got %q", got)
	}

	var pref hdsLaunchPref
	if !artPrefGet(hdsLaunchPrefKey("omp"), &pref) {
		t.Fatal("expected omp launch pref")
	}
	if pref.Model != "auto/gemini-4-neon" || pref.Effort != "high" || len(pref.Recent) != 1 || pref.PermissionMode != herdr.PermissionModeBypass {
		t.Fatalf("unexpected omp pref after rememberPerm: %+v", pref)
	}

	// Updating model/effort via hdsLaunch.remember() must preserve remembered permission mode.
	l := &hdsLaunch{agent: "omp", model: "", effort: ""}
	l.remember()
	if got := hdsSavedPermMode("omp"); got != herdr.PermissionModeBypass {
		t.Fatalf("hdsLaunch.remember wiped permission mode: got %q, want bypass", got)
	}

	// Remembered mode beats host defaultPermissionMode on a fresh new-chat page.
	cr := &hdsCreating{
		agent: "omp",
		launch: &hdsLaunch{
			agent: "omp",
			opts:  herdr.AgentLaunch{DefaultPermissionMode: herdr.PermissionModeAsk},
		},
	}
	if got := cr.resolvePermMode(); got != herdr.PermissionModeBypass {
		t.Fatalf("resolvePermMode with saved bypass = %q, want bypass", got)
	}

	// An agent without a saved mode defers to host defaultPermissionMode.
	crClaude := &hdsCreating{
		agent: "claude",
		launch: &hdsLaunch{
			agent: "claude",
			opts:  herdr.AgentLaunch{DefaultPermissionMode: herdr.PermissionModeBypass},
		},
	}
	if got := crClaude.resolvePermMode(); got != herdr.PermissionModeBypass {
		t.Fatalf("resolvePermMode fallback to host default = %q, want bypass", got)
	}

	// Switching a running pane updates an open untouched new-chat page for the same agent.
	app := &App{}
	app.hds.creating = cr
	app.hdsRememberPerm("omp", herdr.PermissionModeAsk)
	if cr.permMode != herdr.PermissionModeAsk || cr.resolvePermMode() != herdr.PermissionModeAsk {
		t.Fatalf("untouched creating page did not refresh: permMode=%q resolved=%q", cr.permMode, cr.resolvePermMode())
	}

	// Explicit pick on the new-chat page is not overwritten by another pane switch.
	cr.permMode = herdr.PermissionModeBypass
	cr.permTouched = true
	app.hdsRememberPerm("omp", herdr.PermissionModeAsk)
	if cr.resolvePermMode() != herdr.PermissionModeBypass {
		t.Fatalf("touched creating page was overwritten: got %q, want bypass", cr.resolvePermMode())
	}
}

func TestHdsPermAgentResolution(t *testing.T) {
	// omp reports sessionAgent="pi"; it must resolve to "omp", not "pi".
	ompPane := herdr.Pane{ID: "p1", Agent: "omp", SessionAgent: "pi"}
	if got := hdsPanePermAgent(ompPane); got != "omp" {
		t.Fatalf("hdsPanePermAgent(omp) = %q, want omp", got)
	}
	ompChat := herdr.ChatPane{ID: "p1", Agent: "omp", SessionAgent: "pi"}
	if got := hdsChatPanePermAgent(ompChat); got != "omp" {
		t.Fatalf("hdsChatPanePermAgent(omp) = %q, want omp", got)
	}

	// Disconnected pane uses Disconnected.Agent.
	discPane := herdr.Pane{ID: "p2", Disconnected: &herdr.PaneDisconnected{Agent: "claude", SessionID: "s1"}}
	if got := hdsPanePermAgent(discPane); got != "claude" {
		t.Fatalf("hdsPanePermAgent(disconnected) = %q, want claude", got)
	}

	// Sleeping pane falls back to SessionAgent when Agent is empty.
	sleepPane := herdr.Pane{ID: "p3", Sleeping: true, SessionAgent: "codex"}
	if got := hdsPanePermAgent(sleepPane); got != "codex" {
		t.Fatalf("hdsPanePermAgent(sleeping) = %q, want codex", got)
	}

	// Bare shell pane resolves to empty.
	if got := hdsPanePermAgent(herdr.Pane{ID: "p4"}); got != "" {
		t.Fatalf("hdsPanePermAgent(shell) = %q, want empty", got)
	}
}
