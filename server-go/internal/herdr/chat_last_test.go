package herdr

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/herdrtranscript"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/router"
)

// POST /api/herdr/chat/last answers each pane with the last item GET
// /api/herdr/chat?limit=1 would send, null where that route sends no
// item, and leaves out the panes that route defers.
func TestChatLastMatchesChatPage(t *testing.T) {
	reg, _, _, _ := b83Setup(t)
	var page struct {
		Page struct {
			Items []struct {
				ID   string `json:"id"`
				Time string `json:"time"`
			} `json:"items"`
		} `json:"page"`
	}
	if err := json.Unmarshal([]byte(b83Get(t, reg, "/api/herdr/chat?pane=p1&limit=1")), &page); err != nil || len(page.Page.Items) == 0 {
		t.Fatalf("chat page: %v %+v", err, page)
	}
	it := page.Page.Items[len(page.Page.Items)-1]
	w := want(t, reg, "POST", "/api/herdr/chat/last", "application/json", `{"panes":["p1","nope","gone","boom","p1",""]}`, 200)
	got := strings.TrimSpace(w.Body.String())
	wantBody := `{"last":{"p1":{"id":` + strconv.Quote(it.ID) + `,"time":` + strconv.Quote(it.Time) + `},"nope":null}}`
	if got != wantBody {
		t.Fatalf("got  %s\nwant %s", got, wantBody)
	}
}

func TestChatLastBadBody(t *testing.T) {
	reg, _, _, _ := b83Setup(t)
	many := make([]string, chatLastMax+1)
	for i := range many {
		many[i] = strconv.Quote("p" + strconv.Itoa(i))
	}
	for _, body := range []string{`not json`, `{"panes":"p1"}`, `{"panes":[` + strings.Join(many, ",") + `]}`} {
		want(t, reg, "POST", "/api/herdr/chat/last", "application/json", body, 400)
	}
}

// BenchmarkChatLast480 is the desktop's connect on a 480-pane host: each
// pane's last item, by GET /api/herdr/chat?limit=1 per pane (before) or
// POST /api/herdr/chat/last 100 at a time (after).
func BenchmarkChatLast480(b *testing.B) {
	root, _ := filepath.EvalSymlinks(b.TempDir())
	b.Setenv("HOME", filepath.Join(root, "home"))
	b.Setenv("USERPROFILE", filepath.Join(root, "home"))
	b.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(root, "claude"))
	const n = 480
	panes := make([]string, n)
	files := map[string]string{}
	body := strings.Repeat(b83Claude, 50) // 200 lines
	for i := range panes {
		p := "p" + strconv.Itoa(i)
		panes[i] = p
		f := filepath.Join(root, "claude", "projects", "-work", "sess-"+p+".jsonl")
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(body), 0o644); err != nil {
			b.Fatal(err)
		}
		files[p] = f
	}
	s := &Service{DataDir: root, Transcript: func(_ context.Context, pane string) (string, string, string, string, bool, error) {
		return files[pane], "claude", "sess-" + pane, "", true, nil
	}}
	s.chat.models = &herdrtranscript.ModelReader{Alive: func(int) bool { return false }, Now: time.Now}
	reg := router.New("")
	s.Register(reg)
	serve := func(method, target, body string) {
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rt := reg.Lookup(req)
		bb, over, _ := httpx.ReadBody(req, httpx.BodyLimit)
		w := httptest.NewRecorder()
		if err := rt.Handler(w, req, bb, over); err != nil || w.Code != 200 {
			b.Fatalf("%s %s: %v %d", method, target, err, w.Code)
		}
	}
	b.Run("per-pane GET", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			for _, p := range panes {
				serve("GET", "/api/herdr/chat?pane="+p+"&limit=1", "")
			}
		}
	})
	b.Run("batch POST", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			for i := 0; i < n; i += 100 {
				js, _ := json.Marshal(map[string]any{"panes": panes[i:min(i+100, n)]})
				serve("POST", "/api/herdr/chat/last", string(js))
			}
		}
	})
}
