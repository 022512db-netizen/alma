package app

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

func TestUx40ShortCutsLongNames(t *testing.T) {
	if got := ux40Short("alma"); got != "alma" {
		t.Fatalf("short name changed: %q", got)
	}
	long := strings.Repeat("项目名字", 10)
	got := ux40Short(long)
	if utf8.RuneCountInString(got) != ux40NameMax || !strings.HasSuffix(got, "…") {
		t.Fatalf("long name: %q (%d)", got, utf8.RuneCountInString(got))
	}
}

// Regression test for Discord: WuSix — "在 almafilm 中新建对话" (and branch /
// project scope items in Chinese and English) must fit on a single line in the
// thread context menu without wrapping an orphan character onto line 2.
func TestUx40ThreadMenuProjectItemsSingleLine(t *testing.T) {
	prevLang := i18n.Language()
	t.Cleanup(func() { i18n.SetLanguage(prevLang) })

	oldLocal := cvLocalPath
	dir := t.TempDir()
	cvLocalPath = func() string { return filepath.Join(dir, "ls.json") }
	cvLocal.mu.Lock()
	cvLocal.loaded, cvLocal.m = false, nil
	cvLocal.mu.Unlock()
	t.Cleanup(func() {
		cvLocalPath = oldLocal
		cvLocal.mu.Lock()
		cvLocal.loaded, cvLocal.m = false, nil
		cvLocal.mu.Unlock()
		ux39Scope, ux39Loaded = "", false
		ux72Active, ux72Loaded = "", false
		ux42 = ux42State{}
		m1SubReset("sb")
	})

	sp := func(s string) *string { return &s }

	cases := []struct {
		name       string
		lang       string
		ws         api.Workspace
		wantExact  string // non-empty when the full label must fit without truncation
		wantSuffix string // non-empty when the trailing localized action must remain visible
	}{
		{
			name:      "zh-almafilm",
			lang:      "zh",
			ws:        api.Workspace{ID: "w1", Name: "almafilm"},
			wantExact: "在 almafilm 中新建对话",
		},
		{
			name:      "zh-worktree-branch",
			lang:      "zh",
			ws:        api.Workspace{ID: "w1", Name: "almafilm-wt", IsWorktree: true, WorktreeBranch: sp("feat/menu-wrap")},
			wantExact: "在 feat/menu-wrap 分支新建对话",
		},
		{
			name:      "en-ascii-project",
			lang:      "en",
			ws:        api.Workspace{ID: "w1", Name: "almafilm-studio"},
			wantExact: "New chat in almafilm-studio",
		},
		{
			name:       "zh-long-cjk-project",
			lang:       "zh",
			ws:         api.Workspace{ID: "w1", Name: strings.Repeat("人工智能电影制作项目", 3)},
			wantSuffix: "中新建对话",
		},
		{
			name:       "zh-long-cjk-branch",
			lang:       "zh",
			ws:         api.Workspace{ID: "w1", Name: "wt", IsWorktree: true, WorktreeBranch: sp("feat/" + strings.Repeat("超长分支名称", 5))},
			wantSuffix: "分支新建对话",
		},
		{
			name: "en-long-ascii-project",
			lang: "en",
			ws:   api.Workspace{ID: "w1", Name: "super-duper-extremely-long-project-name-for-testing"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			i18n.SetLanguage(tc.lang)
			a, _ := liveApp()
			a.post = func(func()) {}
			a.sb.workspaces = []api.Workspace{tc.ws}
			a.threads[0].WorkspaceID = sp(tc.ws.ID)

			var measuredFullW, measuredOneLineH float32
			var panelW float32
			tt := ui.NewTester(func(c *ui.Context) {
				a.View(c)
				if lbl, ok := a.ux40NewLabelFit(c, &a.threads[0]); ok {
					measuredFullW, measuredOneLineH = c.MeasureText(0, ui.Span{Text: lbl, Size: textSm})
					panelW = ux40MenuWidth(c, 156, lbl)
				}
			}, 1280, 820)
			tt.SetScale(2)
			tt.Frame()
			a.sbOpenMenu("t1", 80, 120)
			for i := 0; i < 6; i++ {
				tt.Advance(100 * time.Millisecond)
				tt.Frame()
			}

			var target string
			if tc.wantExact != "" {
				target = tc.wantExact
			} else {
				// Find the rendered new-chat item text (may be trimmed to fit ux40MenuMax).
				for _, txt := range tt.Texts() {
					if strings.HasPrefix(txt, "在 ") || strings.HasPrefix(txt, "New chat ") {
						target = txt
						break
					}
				}
			}
			if target == "" {
				t.Fatalf("new-chat menu item not found in texts: %q", tt.Texts())
			}
			if tc.wantSuffix != "" && !strings.HasSuffix(target, tc.wantSuffix) {
				t.Fatalf("item %q lost trailing suffix %q", target, tc.wantSuffix)
			}
			if panelW > ux40MenuMax {
				t.Fatalf("panelW=%.2f exceeded ux40MenuMax=%d", panelW, ux40MenuMax)
			}

			rects := tt.FindAll(target)
			if len(rects) == 0 {
				t.Fatalf("item %q not found in layout (texts=%q)", target, tt.Texts())
			}
			// FindAll returns the ButtonBase (Label) and inner ui.Text.
			// Single-line text is ~17.5px tall (12.5*1.4); single-line button is ~27.25px tall.
			// Wrapping onto 2 lines makes the text ~35px and the button ~44.75px tall.
			var maxH, textW float32
			for _, r := range rects {
				if r.H > maxH {
					maxH = r.H
				}
				if textW == 0 || r.W < textW {
					textW = r.W
				}
			}
			if maxH > 30 {
				t.Fatalf("item %q wrapped onto multiple lines (max rect H=%.2f, rects=%+v, panelW=%.2f, fullTextW=%.2f, oneLineH=%.2f)",
					target, maxH, rects, panelW, measuredFullW, measuredOneLineH)
			}
			// Verify the text box itself fits the fitted label cleanly without clipping.
			if textW < measuredFullW {
				t.Fatalf("item %q text box W=%.2f < measured full width %.2f (panelW=%.2f)",
					target, textW, measuredFullW, panelW)
			}
		})
	}
}

// TestUx40MoreSubmenuFilterByProjectSingleLine checks that "只看 {{name}}" in
// the thread menu's More submenu stays on one line for both normal and very
// long CJK project names without overflowing ux40MenuMax.
func TestUx40MoreSubmenuFilterByProjectSingleLine(t *testing.T) {
	prevLang := i18n.Language()
	t.Cleanup(func() { i18n.SetLanguage(prevLang) })

	oldLocal := cvLocalPath
	dir := t.TempDir()
	cvLocalPath = func() string { return filepath.Join(dir, "ls.json") }
	cvLocal.mu.Lock()
	cvLocal.loaded, cvLocal.m = false, nil
	cvLocal.mu.Unlock()
	t.Cleanup(func() {
		cvLocalPath = oldLocal
		cvLocal.mu.Lock()
		cvLocal.loaded, cvLocal.m = false, nil
		cvLocal.mu.Unlock()
		ux39Scope, ux39Loaded = "", false
		ux72Active, ux72Loaded = "", false
		ux42 = ux42State{}
		m1SubReset("sb")
	})

	sp := func(s string) *string { return &s }
	i18n.SetLanguage("zh")

	for _, tc := range []struct {
		name      string
		wsName    string
		wantExact string
	}{
		{name: "zh-almafilm", wsName: "almafilm", wantExact: "只看 almafilm"},
		{name: "zh-long-cjk", wsName: strings.Repeat("人工智能电影制作项目", 3)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := liveApp()
			a.post = func(func()) {}
			a.sb.workspaces = []api.Workspace{{ID: "w1", Name: tc.wsName}}
			a.threads[0].WorkspaceID = sp("w1")

			var measuredW float32
			tt := ui.NewTester(func(c *ui.Context) {
				a.View(c)
				if lbl, ok := a.ux39MenuLabelFit(c, &a.threads[0]); ok {
					measuredW, _ = c.MeasureText(0, ui.Span{Text: lbl, Size: textSm})
				}
			}, 1280, 820)
			tt.SetScale(2)
			tt.Frame()
			a.sbOpenMenu("t1", 80, 120)
			a.sb.subOpen = "more"
			for i := 0; i < 6; i++ {
				tt.Advance(100 * time.Millisecond)
				tt.Frame()
			}

			target := tc.wantExact
			if target == "" {
				for _, txt := range tt.Texts() {
					if strings.HasPrefix(txt, "只看 ") {
						target = txt
						break
					}
				}
			}
			if target == "" {
				t.Fatalf("filter-by-project item not found in texts: %q", tt.Texts())
			}
			rects := tt.FindAll(target)
			if len(rects) == 0 {
				t.Fatalf("item %q not found in layout", target)
			}
			var maxH, maxW, textW float32
			for _, r := range rects {
				if r.H > maxH {
					maxH = r.H
				}
				if r.W > maxW {
					maxW = r.W
				}
				if textW == 0 || r.W < textW {
					textW = r.W
				}
			}
			if maxH > 30 {
				t.Fatalf("item %q wrapped onto multiple lines (max rect H=%.2f, rects=%+v)", target, maxH, rects)
			}
			if maxW > ux40MenuMax {
				t.Fatalf("item %q button W=%.2f exceeded ux40MenuMax=%d", target, maxW, ux40MenuMax)
			}
			if textW < measuredW {
				t.Fatalf("item %q text box W=%.2f < measured width %.2f", target, textW, measuredW)
			}
		})
	}
}

// TestUx40WsMenuDynamicSpacesSingleLine checks that project header context
// menus widen cleanly for dynamic workspace/space names (with checkmarks) and
// never wrap onto two lines even when clamped at ux40MenuMax.
func TestUx40WsMenuDynamicSpacesSingleLine(t *testing.T) {
	prevLang := i18n.Language()
	t.Cleanup(func() { i18n.SetLanguage(prevLang) })

	oldLocal := cvLocalPath
	dir := t.TempDir()
	cvLocalPath = func() string { return filepath.Join(dir, "ls.json") }
	cvLocal.mu.Lock()
	cvLocal.loaded, cvLocal.m = false, nil
	cvLocal.mu.Unlock()
	t.Cleanup(func() {
		cvLocalPath = oldLocal
		cvLocal.mu.Lock()
		cvLocal.loaded, cvLocal.m = false, nil
		cvLocal.mu.Unlock()
		ux39Scope, ux39Loaded = "", false
		ux72Active, ux72Loaded = "", false
		ux42 = ux42State{}
	})

	i18n.SetLanguage("zh")
	a, _ := liveApp()
	a.post = func(func()) {}
	a.settingsTree = map[string]any{}
	a.sidebarMode = "project"
	a.sb.workspaces = []api.Workspace{{ID: "w1", Name: "almafilm"}}
	medium := "AI 电影制作工作室"
	longName := strings.Repeat("超长工作区名称测试", 4)
	a.ux72Save([]ux72Space{
		{ID: "sp1", Name: medium, Projects: []string{"w1"}},
		{ID: "sp2", Name: longName},
	})

	var measuredMediumW float32
	tt := ui.NewTester(func(c *ui.Context) {
		a.View(c)
		measuredMediumW, _ = c.MeasureText(0, ui.Span{Text: medium, Size: textSm})
	}, 1280, 820)
	tt.SetScale(2)
	tt.Frame()
	a.sb.wsMenu = &sbWsMenuState{wsID: "w1", x: 80, y: 120}
	for i := 0; i < 6; i++ {
		tt.Advance(100 * time.Millisecond)
		tt.Frame()
	}

	for _, name := range []string{medium, longName} {
		rects := tt.FindAll(name)
		if len(rects) == 0 {
			t.Fatalf("space item %q not found in ws menu (texts=%q)", name, tt.Texts())
		}
		var maxH, maxW, textW float32
		for _, r := range rects {
			if r.H > maxH {
				maxH = r.H
			}
			if r.W > maxW {
				maxW = r.W
			}
			if textW == 0 || r.W < textW {
				textW = r.W
			}
		}
		if maxH > 30 {
			t.Fatalf("space item %q wrapped onto multiple lines (max rect H=%.2f, rects=%+v)", name, maxH, rects)
		}
		if maxW > ux40MenuMax {
			t.Fatalf("space item %q button W=%.2f exceeded ux40MenuMax=%d", name, maxW, ux40MenuMax)
		}
		if name == medium && textW < measuredMediumW {
			t.Fatalf("checked space item %q text box W=%.2f < measured width %.2f", name, textW, measuredMediumW)
		}
	}
}
