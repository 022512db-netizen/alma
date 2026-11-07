//go:build e2e

package app

// d2: the herdr chat pane's look against the Electron reference
// (d2-out/refsrc/d2-ref.tmpl.mjs) with every kind of item: a pasted image,
// steps, a divider notice, event lines (done, failed, agent), a slash
// command and its output, a recap, a teammate's message, a long notice, a
// message sent while working, queued messages and the session footer; the
// glass to-bottom button; the event lines and teammate opened; the image's
// Annotate on hover; and a new chat with nothing said yet.

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// d2LoadFixture is hdc2's fixture plus testdata/d2_fixtures.json.
func d2LoadFixture(t *testing.T, fx *hdcFixture) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "d2_fixtures.json"))
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		Panes   json.RawMessage            `json:"panes"`
		Tabs    json.RawMessage            `json:"tabs"`
		Chats   map[string]json.RawMessage `json:"chats"`
		Screens map[string]string          `json:"screens"`
	}
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	var more hdcFixture
	snap, _ := json.Marshal(map[string]any{"snapshot": map[string]any{"panes": d.Panes, "tabs": d.Tabs}})
	if err := json.Unmarshal(snap, &more); err != nil {
		t.Fatal(err)
	}
	fx.Snapshot.Panes = append(fx.Snapshot.Panes, more.Snapshot.Panes...)
	fx.Snapshot.Tabs = append(fx.Snapshot.Tabs, more.Snapshot.Tabs...)
	for k, v := range d.Chats {
		fx.Chats[k] = v
	}
	for k, v := range d.Screens {
		fx.Screens[k] = v
	}
}

// d2E2ESetup is hdc2E2ESetup over the d2 fixture.
func d2E2ESetup(t *testing.T, dark bool) *hdcE2E {
	t.Helper()
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	fx, _ := hdc2LoadFixture(t)
	d2LoadFixture(t, fx)
	shotPNG, err := os.ReadFile(filepath.Join("testdata", "hdc2_shot.png"))
	if err != nil {
		t.Fatal(err)
	}
	srv := hdcFakeHerdr(t, fx, func(mux *http.ServeMux) {
		mux.HandleFunc("/api/herdr/file", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/png")
			w.Write(shotPNG)
		})
	})
	b := herdr.NewChatBackend("local", srv.URL)
	store := herdr.NewStore(&herdr.Backend{HostID: "local", Base: srv.URL, HTTP: http.DefaultClient})
	e := &hdcE2E{cur: "p4"}
	sels := map[string]*hdcSel{}
	hdcTestSelect = func(a *App) *hdcSel {
		s := sels[e.cur]
		if s == nil {
			cp := fx.pane(e.cur)
			s = &hdcSel{HostID: "local", HostName: "This Mac", Backend: b, Pane: cp, Store: store,
				Raw: herdr.Pane{ID: cp.ID, WorkspaceID: cp.WorkspaceID, TabID: cp.TabID, Cwd: cp.Cwd, Agent: cp.Agent, Title: cp.Title,
					AgentStatus: herdr.AgentStatus(cp.AgentStatus), SessionAgent: cp.SessionAgent, SessionKind: cp.SessionKind, SessionID: cp.SessionID, Scrollback: -1}}
			sels[e.cur] = s
		}
		return s
	}
	t.Cleanup(func() { hdcTestSelect = nil })
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	view := func(c *ui.Context) {
		pl := a.palette(c)
		cgDocRoot(ui.Box(c).Fill().Background(pl.Background)).Children(func() {
			ui.Column(c.Key("hdc-e2e-main")).Fill().Padding(39, 0, 0, 266).Children(func() {
				a.hdcPane(c, pl)
			})
		})
	}
	t.Cleanup(a.Close)
	e.a, e.p = a, p
	if base := os.Getenv("ALMA_E2E_URL"); base != "" {
		a.Connect(base)
		// a.client goes in through the pump, and the tester draws a frame
		// as it is made: before that, or the chat's images find no client
		// (gwThumb then fails for good).
		e.drain()
	}
	tt := ui.NewTester(view, 1280, 820)
	tt.SetScale(2)
	tt.SetDark(dark)
	e.tt = tt
	return e
}

func testE2ED2Hist(t *testing.T, dark bool) {
	scheme := "light"
	if dark {
		scheme = "dark"
	}
	e := d2E2ESetup(t, dark)
	tt := e.tt
	e.until(t, "history", func() bool { return tt.HasText("Then open a PR.") })
	tt.Move(640, 5)
	e.idle(1500 * time.Millisecond)
	shot(t, tt, "history-"+scheme)

	// Scrolled up: the glass to-bottom button.
	// A mouse wheel's notch glides up from the end (Wheel, not Scroll:
	// pinning the end in every frame used to stop the glide).
	tt.Move(800, 400)
	tt.Wheel(800, 400, 0, -500)
	e.idle(900 * time.Millisecond)
	tt.Move(640, 5)
	e.idle(600 * time.Millisecond)
	shot(t, tt, "history-up-"+scheme)
	tt.Move(778, 696)
	e.idle(400 * time.Millisecond)
	shot(t, tt, "tobottom-hover-"+scheme)

	// Back down; open the e2e and lint event lines and the teammate's card.
	tt.Scroll(800, 400, 0, 100000)
	e.idle(800 * time.Millisecond)
	for _, s := range []string{"e2e", "lint", "Message from @reviewer"} {
		for _, r := range tt.FindAll(s) {
			if r.X > 280 && r.Y > 80 && r.Y < 700 {
				tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
				break
			}
		}
		e.idle(600 * time.Millisecond)
	}
	tt.Scroll(800, 400, 0, 100000)
	e.idle(700 * time.Millisecond)
	tt.Move(640, 5)
	e.idle(500 * time.Millisecond)
	shot(t, tt, "expanded-"+scheme)

	// The user's image, hovered: Annotate.
	tt.Scroll(800, 400, 0, -100000)
	e.idle(900 * time.Millisecond)
	if r, ok := tt.Find("The e2e suite is flaky on CI. Here is the failing run:"); ok {
		tt.Move(r.X+r.W-40, r.Y-60)
		e.idle(500 * time.Millisecond)
		shot(t, tt, "imghover-"+scheme)
	}

	// A new chat: nothing said yet.
	e.cur = "p5"
	tt.Frame()
	e.idle(3 * time.Second)
	tt.Move(640, 5)
	e.idle(600 * time.Millisecond)
	shot(t, tt, "empty-"+scheme)
}

func TestE2ED2HistLight(t *testing.T) { testE2ED2Hist(t, false) }
func TestE2ED2HistDark(t *testing.T)  { testE2ED2Hist(t, true) }
