//go:build e2e

package app

// The file preview's Quote popup in a herdr chat's dock (hd_quote.go): the
// herdr page has no Alma thread, and each of its actions used to work on
// Alma's own composer, which is not there — a click did nothing. Here each
// one has to show in the pane's composer, and what the agent is sent has
// to carry it.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestE2EHdQuote(t *testing.T) {
	if os.Getenv("ALMA_E2E_URL") == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	for _, dark := range []bool{false, true} {
		scheme := artScheme(dark)
		t.Run(scheme, func(t *testing.T) {
			name := func(s string) string { return "hd-quote-" + s + "-" + scheme }
			repo, err := filepath.EvalSymlinks(artSeedRepo(t))
			if err != nil {
				t.Fatal(err)
			}
			notes := "# Release notes\n\nRun the hard labor skill before shipping a build.\n\n" +
				"Keep the changelog short.\n\n这一段是中文说明，发布之前请先跑一遍测试。\n"
			if err := os.WriteFile(filepath.Join(repo, "NOTES.md"), []byte(notes), 0o644); err != nil {
				t.Fatal(err)
			}
			hdcE2EFixture = func(fx *hdcFixture) {
				hdArtChat(fx, "p2", repo, "main", []any{
					map[string]any{"id": "u1", "kind": "user", "text": "Look over the release notes.", "time": "2026-11-30T09:00:00Z"},
					map[string]any{"id": "a1", "kind": "assistant", "text": "Done — `NOTES.md` reads fine.", "time": "2026-11-30T09:01:00Z"},
				})
			}
			hdcE2ESnapshot = func(s string) string { return hdArtSnapshot(s, map[string]string{"p2": repo}) }
			var mu sync.Mutex
			var prompts []string
			hdcE2ERPC = func(method string, params map[string]any) {
				if method == "agent.prompt" {
					text, _ := params["text"].(string)
					mu.Lock()
					prompts = append(prompts, text)
					mu.Unlock()
				}
			}
			oldTx := czTranslateSegments
			var txSegs []string
			czTranslateSegments = func(_ *api.Client, _ context.Context, segs []string, _ string) ([]string, error) {
				mu.Lock()
				txSegs = append([]string(nil), segs...)
				mu.Unlock()
				out := make([]string, len(segs))
				for i := range segs {
					out[i] = "This section is in Chinese: run the tests once before you release."
				}
				return out, nil
			}
			hdcE2EDock, hdcE2EToasts = true, true
			t.Cleanup(func() {
				hdcE2EFixture, hdcE2ESnapshot, hdcE2ERPC, hdcE2EDock, hdcE2EToasts = nil, nil, nil, false, false
				czTranslateSegments = oldTx
			})
			lastPrompt := func() string {
				mu.Lock()
				defer mu.Unlock()
				if len(prompts) == 0 {
					return ""
				}
				return prompts[len(prompts)-1]
			}

			e := hdcE2ESetup(t, dark)
			a, tt := e.a, e.tt
			e.cur = "p2"
			tt.Frame()
			e.until(t, "p2's transcript", func() bool { return tt.HasText("Look over the release notes.") })
			e.until(t, "the dock's rail", func() bool { return tt.HasText("Files") })
			if err := tt.Click("Files"); err != nil {
				t.Fatalf("%v; texts: %s", err, strings.Join(tt.Texts(), " | "))
			}
			s := a.artS()
			e.until(t, "p2's workspace", func() bool { return s.open && !s.binding && s.wsID != "" })
			a.artSetTab(artTabFiles)
			e.until(t, "the tree", func() bool { return s.files.loaded && tt.HasText("NOTES.md") })
			a.artSelectFile(s, "NOTES.md")
			e.until(t, "NOTES.md's preview", func() bool {
				v := &s.files.view
				return v.path == "NOTES.md" && !v.loading && tt.HasText("Run the hard labor skill before shipping a build.")
			})
			d := a.hdQuoteDraft()
			if d == nil {
				t.Fatal("no herdr composer for the dock's owner")
			}
			// selectLine double-clicks the paragraph: the line is the selection.
			selectLine := func(text string) {
				t.Helper()
				line := e.find(t, text)
				for i := 0; i < 3; i++ { // a triple click takes the line (a double click, a word)
					tt.Press(line.X+40, line.Y+line.H/2)
					tt.Release(line.X+40, line.Y+line.H/2)
					e.idle(40 * time.Millisecond)
				}
				e.idle(500 * time.Millisecond)
				if !a.tk.qPop.open {
					t.Fatalf("no quote popup over %q", text)
				}
			}
			send := func(text string) string {
				t.Helper()
				tt.Type(text)
				e.idle(200 * time.Millisecond)
				mu.Lock()
				n := len(prompts)
				mu.Unlock()
				tt.Key(0, ui.KeyEnter)
				e.until(t, "the agent's prompt", func() bool { mu.Lock(); defer mu.Unlock(); return len(prompts) > n })
				return lastPrompt()
			}

			// Quote selection: the card over the herdr composer, the
			// caret in it, and the agent gets the passage and where it is.
			selectLine("Run the hard labor skill before shipping a build.")
			for _, want := range []string{"Quote selection", "Add as reference"} {
				if !tt.HasText(want) {
					t.Errorf("the popup has no %q", want)
				}
			}
			shot(t, tt, name("1-popup"))
			if err := tt.Click("Quote selection"); err != nil {
				t.Fatal(err)
			}
			e.idle(600 * time.Millisecond)
			if a.tk.qPop.open {
				t.Error("the popup stayed open after Quote selection")
			}
			if a.tk.quote != nil {
				t.Error("Quote selection went to Alma's composer, which the herdr page does not show")
			}
			q := d.quote
			if q == nil || q.filePath != "NOTES.md" || q.start != 3 || !strings.Contains(q.content, "hard labor skill") {
				t.Fatalf("herdr composer quote %+v", q)
			}
			if !tt.HasText("L3-3") && !tt.HasText("L3") {
				t.Errorf("the quote card shows no line: %s", strings.Join(tt.Texts(), " | "))
			}
			if active, _ := tt.TextInputActive(); !active {
				t.Error("the composer did not take the focus")
			}
			shot(t, tt, name("2-quote-card"))
			got := send("Why before shipping?")
			want := hdQuoteSend(q, "Why before shipping?")
			if got != want {
				t.Errorf("the agent got %q, want %q", got, want)
			}
			if !strings.HasPrefix(got, "> Run the hard labor skill before shipping a build.\n>\n> — NOTES.md:3") {
				t.Errorf("the prompt does not open with the quote: %q", got)
			}
			e.idle(600 * time.Millisecond)
			if d.quote != nil {
				t.Error("the quote stayed after the send")
			}
			shot(t, tt, name("3-quote-sent"))

			// Add as reference: NOTES.md:5 as an attachment, sent in front.
			selectLine("Keep the changelog short.")
			if err := tt.Click("Add as reference"); err != nil {
				t.Fatal(err)
			}
			e.idle(600 * time.Millisecond)
			if a.tk.qPop.open {
				t.Error("the popup stayed open after Add as reference")
			}
			if len(d.atts) != 1 || d.atts[0].path != "NOTES.md:5" {
				t.Fatalf("herdr composer attachments %+v", d.atts)
			}
			if !tt.HasText("NOTES.md L5") {
				t.Errorf("no reference tile: %s", strings.Join(tt.Texts(), " | "))
			}
			if !tt.HasText("Added to the message as a reference") {
				t.Error("no feedback for Add as reference")
			}
			shot(t, tt, name("4-reference"))
			if got := send("Tighten this."); got != "NOTES.md:5 Tighten this." {
				t.Errorf("the agent got %q", got)
			}
			e.idle(600 * time.Millisecond)
			shot(t, tt, name("5-reference-sent"))

			// Translate: the passage reads translated where it stands.
			selectLine("这一段是中文说明，发布之前请先跑一遍测试。")
			if err := tt.Click("Translate"); err != nil {
				t.Fatalf("%v; texts: %s", err, strings.Join(tt.Texts(), " | "))
			}
			e.until(t, "the translation", func() bool {
				return tt.HasText("This section is in Chinese: run the tests once before you release.")
			})
			if len(txSegs) != 1 || !strings.Contains(txSegs[0], "中文说明") {
				t.Errorf("translated %q", txSegs)
			}
			if a.tk.qPop.open {
				t.Error("the popup stayed open after Translate")
			}
			shot(t, tt, name("6-translated"))
		})
	}
}
