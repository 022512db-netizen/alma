package app

import (
	"bytes"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

func TestIsAgyACP(t *testing.T) {
	for cmd, want := range map[string]bool{
		"agy": true, "agy-acp": true, "/Users/x/.local/bin/agy": true, `C:\npm\agy-acp.cmd`: true, "AGY.EXE": true,
		"claude-code-acp": false, "gemini": false, "agyx": false, "": false,
	} {
		if got := isAgyACP(cmd); got != want {
			t.Errorf("isAgyACP(%q) = %v, want %v", cmd, got, want)
		}
	}
}

// TestAgyQuotaBox: an Antigravity provider reads `agy usage` through the
// server and shows each group's limits with what is left; another ACP
// agent shows no quota (Discord: GuanM).
func TestAgyQuotaBox(t *testing.T) {
	var calls int
	fail := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/acp/agy-usage" {
			http.NotFound(w, r)
			return
		}
		calls++
		if fail {
			w.WriteHeader(500)
			fmt.Fprint(w, `{"error":"agy is not installed"}`)
			return
		}
		soon := time.Now().Add(3 * time.Hour).UTC().Format(time.RFC3339)
		later := time.Now().Add(70 * time.Hour).UTC().Format(time.RFC3339)
		fmt.Fprintf(w, `{"windows":[{"group":"Gemini Models","window":"weekly","remaining":95,"resetsAt":%q},{"group":"Gemini Models","window":"fiveHour","remaining":18,"resetsAt":%q},{"group":"Claude and GPT models","window":"weekly","remaining":100},{"group":"Claude and GPT models","window":"fiveHour","remaining":100}]}`, later, soon)
	}))
	defer srv.Close()

	a := New()
	posted := make(chan func(), 16)
	a.post = func(fn func()) { posted <- fn }
	a.client = api.NewClient(srv.URL)
	st := &provState{}
	prov := &api.ProvConfig{ID: "antigravity-acp", Type: "acp", AcpCommand: "agy", AcpArgs: []string{"acp"}}
	p := theme.Light()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Padding(16).Width(560).Background(p.Background).Children(func() {
			a.agyQuotaBox(c, p, st, prov)
		})
	}, 592, 230)
	tt.SetScale(2)
	run := func(cond func() bool) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for !cond() {
			select {
			case fn := <-posted:
				fn()
			case <-deadline:
				t.Fatal("timed out")
			case <-time.After(5 * time.Millisecond):
			}
			tt.Frame()
		}
		tt.Frame()
	}
	tt.Frame()
	run(func() bool { return !st.agyQuota.loading && st.agyQuota.asked })
	texts := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"Gemini Models · Weekly", "Gemini Models · 5-hour", "95% left", "18% left", "Claude and GPT models · 5-hour"} {
		if !strings.Contains(texts, want) {
			t.Errorf("missing %q in\n%s", want, texts)
		}
	}
	if n := strings.Count(texts, "resets "); n != 2 {
		t.Errorf("%d reset times, want 2 (an untouched limit has none)", n)
	}
	if dir := os.Getenv("AGY_SHOTS"); dir != "" {
		var b bytes.Buffer
		_ = png.Encode(&b, tt.Image())
		_ = os.WriteFile(dir+"/agy-quota.png", b.Bytes(), 0o644)
	}

	// agy not installed or signed out: say so.
	fail = true
	st.agyQuota = agyQuotaState{}
	tt.Frame()
	run(func() bool { return !st.agyQuota.loading && st.agyQuota.asked })
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "Couldn't read agy usage") {
		t.Errorf("no failure message: %v", tt.Texts())
	}

	before := calls
	prov.AcpCommand = "claude-code-acp"
	st.agyQuota = agyQuotaState{}
	tt.Frame()
	tt.Frame()
	if calls != before || st.agyQuota.asked {
		t.Error("a non-agy ACP provider asked agy for its quota")
	}
	if strings.Contains(strings.Join(tt.Texts(), "\n"), "Usage Quota") {
		t.Error("a non-agy ACP provider shows a quota box")
	}
}
