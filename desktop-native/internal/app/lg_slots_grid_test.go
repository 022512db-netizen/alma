package app

import (
	"bytes"
	"encoding/json"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// lgGridServer is lgFakeSquad already assembled, with one more unit, eve,
// in the barracks but not in the squad; squad/update takes new slots.
type lgGridServer struct {
	mu     sync.Mutex
	squad  map[string]any
	update map[string]any
}

const lgGridEve = `{"id":"u5","callsign":"eve","role":"eng","agent":"pi","notes":[],"stats":{"ops":1,"wins":1,"reworks":0,"minutes":5},"rank":1,"rankName":"Corporal","squads":[],"createdAt":1}`

func (f *lgGridServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	units := func() []any {
		out := []any{}
		for _, sl := range f.squad["slots"].([]any) {
			out = append(out, sl.(map[string]any)["unit"])
		}
		return out
	}
	switch r.URL.Path {
	case "/api/legion/squads":
		_ = json.NewEncoder(w).Encode(map[string]any{"squads": []any{f.squad}})
	case "/api/legion/roster":
		all := units()
		var eve map[string]any
		_ = json.Unmarshal([]byte(lgGridEve), &eve)
		in := false
		for _, u := range all {
			in = in || u.(map[string]any)["id"] == "u5"
		}
		if !in {
			all = append(all, eve)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"units": all})
	case "/api/legion/squad/update":
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &f.update)
		var eve map[string]any
		_ = json.Unmarshal([]byte(lgGridEve), &eve)
		slots := f.squad["slots"].([]any)
		slots = append(slots, map[string]any{"unitId": "u5", "unit": eve, "recruit": false})
		f.squad["slots"] = slots
		_ = json.NewEncoder(w).Encode(f.squad)
	default:
		w.WriteHeader(404)
		_, _ = w.Write([]byte(`{"error":"not found"}`))
	}
}

// TestLegionSlotsLineUp: the squad's cards are a grid of equal columns, so
// a card on the second line sits under the first line's and is as wide;
// they were a wrapping row whose short last line grew wider and out of
// step (Discord: Freedom). From barracks adds someone already in the
// barracks from the squad view.
func TestLegionSlotsLineUp(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	var sq map[string]any
	if err := json.Unmarshal([]byte(lgFakeSquad), &sq); err != nil {
		t.Fatal(err)
	}
	sq["scaffold"] = nil
	fs := &lgGridServer{squad: sq}
	srv := httptest.NewServer(fs)
	defer srv.Close()

	a := New()
	defer a.cancel()
	posted := make(chan func(), 64)
	a.post = func(fn func()) { posted <- fn }
	a.client = api.NewClient(srv.URL)
	a.sb.workspaces = []api.Workspace{{ID: "p1", Path: "/x/alma", Name: "alma"}}
	a.lg().place = "p1"
	p := theme.Light()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(900).Height(1100).Background(p.Background).Children(func() {
			a.lgPage(c, p)
		})
	}, 900, 1100)
	run := func(what string, cond func() bool) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for !cond() {
			select {
			case fn := <-posted:
				fn()
			case <-deadline:
				t.Fatalf("timed out waiting for %s\n%s", what, strings.Join(tt.Texts(), "\n"))
			case <-time.After(5 * time.Millisecond):
			}
			tt.Frame()
		}
		for range 3 {
			tt.Advance(400 * time.Millisecond)
			tt.Frame()
		}
	}
	tt.Frame()
	run("the squad", func() bool { return tt.HasText("Dune") && tt.HasText("From barracks") })

	shot := func(name string) {
		if dir := os.Getenv("ALMA_SHOTS"); dir != "" {
			var b bytes.Buffer
			_ = png.Encode(&b, tt.Image())
			_ = os.WriteFile(filepath.Join(dir, name), b.Bytes(), 0o644)
		}
	}
	shot("legion-grid.png")
	card := func(name string) ui.Rect {
		t.Helper()
		for _, r := range tt.FindAll(name) {
			if r.H > 40 { // the card's label, not the callsign's text
				return r
			}
		}
		t.Fatalf("no card %q", name)
		return ui.Rect{}
	}
	ada, bolt, cleo, dune := card("Ada"), card("Bolt"), card("Cleo"), card("Dune")
	if ada.Y != bolt.Y || bolt.Y != cleo.Y || dune.Y <= ada.Y {
		t.Fatalf("expected three on the first line, one on the second: ada %v bolt %v cleo %v dune %v", ada, bolt, cleo, dune)
	}
	if dune.X != ada.X || dune.W != ada.W || bolt.W != ada.W || cleo.W != ada.W {
		t.Fatalf("cards out of step: ada %v bolt %v cleo %v dune %v", ada, bolt, cleo, dune)
	}

	if err := tt.Click("From barracks"); err != nil {
		t.Fatal(err)
	}
	run("the picker", func() bool { return tt.HasText("Eve") })
	shot("legion-pick.png")
	if tt.HasText("Everyone in the barracks") {
		t.Fatal("eve is free, the picker says everyone is in")
	}
	if err := tt.Click("Eve"); err != nil {
		t.Fatal(err)
	}
	run("eve in the squad", func() bool {
		fs.mu.Lock()
		defer fs.mu.Unlock()
		return fs.update != nil
	})
	fs.mu.Lock()
	up := fs.update
	fs.mu.Unlock()
	slots, _ := up["slots"].([]any)
	if up["squad"] != "sq1" || len(slots) != 5 || slots[4].(map[string]any)["unitId"] != "u5" || slots[1].(map[string]any)["area"] != "desktop-native" {
		t.Fatalf("update body = %v", up)
	}
	run("the empty picker", func() bool { return tt.HasText("Everyone in the barracks is already in this squad.") })
}

func TestLegionFormationTips(t *testing.T) {
	for _, f := range []string{"relay", "pincer", "race", "cover"} {
		if lgFormationTip(f) == "" {
			t.Errorf("no tip for %s", f)
		}
	}
	for w, want := range map[float32]int{0: 3, 150: 1, 390: 1, 394: 2, 780: 3, 1000: 5} {
		if got := lgSlotCols(w); got != want {
			t.Errorf("lgSlotCols(%v) = %d, want %d", w, got, want)
		}
	}
}
