package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// The card offers the thread's project (a worktree's parent), never the
// default, a temporary or a hidden per-chat workspace; tpSet adds and
// removes it in security.trustedWorkspaceIds and keeps the other keys
// (X: @fukui_wuzhi).
func TestTrustProject(t *testing.T) {
	a := &App{}
	s := func(v string) *string { return &v }
	a.sb.workspaces = []api.Workspace{
		{ID: "proj", ShowInList: true},
		{ID: "wt", IsWorktree: true, ParentWorkspaceID: s("proj")},
		{ID: "def", ShowInList: true, IsDefault: true},
		{ID: "tmp", ShowInList: true, IsTemporary: true},
		{ID: "sess", ShowInList: false},
	}
	a.threads = []api.Thread{
		{ID: "t-proj", WorkspaceID: s("proj")},
		{ID: "t-wt", WorkspaceID: s("wt")},
		{ID: "t-def", WorkspaceID: s("def")},
		{ID: "t-tmp", WorkspaceID: s("tmp")},
		{ID: "t-sess", WorkspaceID: s("sess")},
		{ID: "t-none"},
	}
	for tid, want := range map[string]string{"t-proj": "proj", "t-wt": "proj", "t-def": "", "t-tmp": "", "t-sess": "", "t-none": "", "missing": ""} {
		got := ""
		if ws := a.tpProjectOf(tid); ws != nil {
			got = ws.ID
		}
		if got != want {
			t.Errorf("tpProjectOf(%s) = %q, want %q", tid, got, want)
		}
	}
	a.settingsTree = map[string]any{"security": map[string]any{"autoApproveToolRequests": false}}
	a.tpSet("proj", true)
	a.tpSet("other", true)
	a.tpSet("proj", true)
	if got := a.tpIDs(); !slices.Equal(got, []string{"other", "proj"}) {
		t.Fatalf("after trusting: %v", got)
	}
	a.tpSet("other", false)
	if got := a.tpIDs(); !slices.Equal(got, []string{"proj"}) || !a.tpTrusted("proj") || a.tpTrusted("other") {
		t.Fatalf("after untrusting: %v", got)
	}
	if v := a.settingsTree["security"].(map[string]any)["autoApproveToolRequests"]; v != false {
		t.Fatalf("autoApproveToolRequests lost: %v", v)
	}
}

// The card of a chat in a project shows "Trust this project" beside the
// approve-all link, and a click trusts that project; a chat without one
// shows only the approve-all link. ALMA_TRUST_SHOTS saves the cards.
func TestTrustProjectCard(t *testing.T) {
	i18n.SetLanguage("en")
	dir := os.Getenv("ALMA_TRUST_SHOTS")
	for _, mode := range []string{"light", "dark"} {
		a, _ := liveApp()
		a.settingsTree = map[string]any{"general": map[string]any{"theme": mode}}
		a.themeSetting = mode
		s := func(v string) *string { return &v }
		a.sb.workspaces = []api.Workspace{{ID: "proj", Name: "alma", ShowInList: true}}
		a.threads = append(a.threads, api.Thread{ID: "tp", WorkspaceID: s("proj")})
		inProj := &api.ApprovalRequest{RequestID: "r1", Source: "bash", ThreadID: "tp", Title: "Allow Bash Command?", Message: "pnpm install",
			Metadata: map[string]any{"command": "pnpm install", "description": "Installs the project's dependencies", "riskLevel": "medium", "mightModifyFiles": true, "basis": "model"}}
		loose := &api.ApprovalRequest{RequestID: "r2", Source: "bash", ThreadID: "t1", Title: "Allow Bash Command?", Message: "ls"}
		tt := ui.NewTester(func(c *ui.Context) {
			p := a.palette(c)
			ui.Column(c).FillWidth().FillHeight().Background(p.Background).Padding(20).Gap(16).Children(func() {
				ui.Column(c.Key("a")).Width(640).Children(func() { a.msgApprovalCard(c, p, inProj) })
				ui.Column(c.Key("b")).Width(640).Children(func() { a.msgApprovalCard(c, p, loose) })
			})
		}, 700, 520)
		tt.SetScale(2)
		tt.SetDark(mode == "dark")
		frames := func() {
			for i := 0; i < 10; i++ {
				tt.Advance(16 * time.Millisecond)
				tt.Frame()
			}
		}
		frames()
		trust := "Trust this project — stop asking for its tools"
		// A link is in Texts twice (its label and its text): one card's
		// worth of trust links, two cards' worth of approve-all links.
		all := strings.Join(tt.Texts(), "\n")
		if n, m := strings.Count(all, trust), strings.Count(all, "Run every tool without asking from now on"); n == 0 || 2*n != m {
			t.Fatalf("%s: %d trust links for %d approve-all links, want only the project chat's card: %q", mode, n, m, tt.Texts())
		}
		if dir != "" {
			var buf bytes.Buffer
			if err := png.Encode(&buf, tt.Image()); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "trust-card-"+mode+".png"), buf.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := tt.Click(trust); err != nil {
			t.Fatal(err)
		}
		frames()
		if !a.tpTrusted("proj") {
			t.Fatalf("%s: the click did not trust the project: %v", mode, a.tpIDs())
		}
	}
}
