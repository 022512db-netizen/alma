package app

import (
	"bytes"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// TestStoreShotChat draws the Chrome Web Store's first picture, a chat that
// used the browser, into $ALMA_STORE_SHOTS/chat.png:
// scripts/shots-chrome-store.mjs puts it on its backdrop.
func TestStoreShotChat(t *testing.T) {
	dir := os.Getenv("ALMA_STORE_SHOTS")
	if dir == "" {
		t.Skip("ALMA_STORE_SHOTS not set")
	}
	prev := i18n.Language()
	i18n.SetLanguage("en")
	defer i18n.SetLanguage(prev)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{}`)) }))
	defer srv.Close()

	a, ts := liveApp()
	a.client = api.NewClient(srv.URL)
	a.sidebarShown = true
	now := time.Now()
	a.threads = nil
	for i, title := range []string{"November invoice from Northwind", "Rooms for the offsite", "Reply to the landlord", "Compare train times",
		"Sourdough starter schedule", "Book notes: The Design of Everyday Things", "Weekly running plan"} {
		id := "t1"
		if i > 0 {
			id = title
		}
		a.threads = append(a.threads, api.Thread{ID: id, Title: title, UpdatedAt: now.Add(-time.Duration(i) * time.Minute).UTC().Format(time.RFC3339)})
	}
	ts.data.Thread = a.threads[0]
	a.cmp.models = []api.CmpModel{{ProviderID: "an", ProviderName: "Anthropic", ProviderType: "anthropic", ID: "claude-sonnet-5-6", Name: "Claude Sonnet 5.6",
		Capabilities: api.CmpCaps{FunctionCalling: true, Reasoning: true}}}
	ts.data.Model = "an:claude-sonnet-5-6"
	ran := func(cmd, out string) api.Part {
		return bgdCall(t, cmd, map[string]any{"stdout": out, "stderr": "", "exitCode": 0}, "")
	}
	d0, d1 := 0, 1
	ts.data.Messages = []api.Message{
		bgdMsg("u1", "user", narrowPart(t, map[string]any{"type": "text", "text": "Find the November invoice from Northwind. Why is it higher than October's?"})),
		bgdMsg("a1", "assistant",
			ran("alma browser open https://billing.example/invoices", "Invoices"),
			ran("alma browser click e7", "Invoice NW-2398"),
			narrowPart(t, map[string]any{"type": "text", "state": "done", "text": "It's **NW-2398**, from November 1: **$212.50**, paid on November 3.\n\n" +
				"October was $184.00. The plan costs the same in both months. The difference is one new line:\n\n" +
				"| Item | October | November |\n| --- | --- | --- |\n| Team plan, 8 seats | $184.00 | $184.00 |\n| Extra storage, 100 GB | – | $28.50 |\n| **Total** | **$184.00** | **$212.50** |\n\n" +
				"December is back to $184.00, so the storage was only for one month."})),
	}
	ts.data.Messages[0].Metadata, ts.data.Messages[1].Metadata = api.Meta{Depth: &d0}, api.Meta{Depth: &d1}

	tt := ui.NewTester(a.View, 1160, 640)
	tt.SetScale(2)
	bgdSettle(tt)
	bgdSettle(tt)
	var b bytes.Buffer
	if err := png.Encode(&b, tt.Image()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "chat.png"), b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}
