//go:build e2e

package app

// A card's files, against the real alma-server's boards (ALMA_E2E_URL;
// herdr is the fake): a new card with two images and a PDF picked in the
// composer shows their thumbnails on the board; its details show every
// file, an image opens over the page; a file comes off with ×, a pasted
// screenshot and a dropped file go on, and the server keeps what the
// details show.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestE2EBdFilesLight(t *testing.T) { bdFilesE2E(t, false) }
func TestE2EBdFilesDark(t *testing.T)  { bdFilesE2E(t, true) }

// bdShotPNG draws a picture to attach: a window-like card on a tinted
// backdrop, so the thumbnails read as screenshots.
func bdShotPNG(t *testing.T, path string, w, h int, bg, accent color.RGBA, round bool) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			f := float64(y) / float64(h)
			img.Set(x, y, color.RGBA{uint8(float64(bg.R) * (1 - .25*f)), uint8(float64(bg.G) * (1 - .25*f)), uint8(float64(bg.B) * (1 - .15*f)), 255})
		}
	}
	cx, cy := w/2, h/2
	for y := h / 5; y < h*4/5; y++ {
		for x := w / 6; x < w*5/6; x++ {
			c := color.RGBA{255, 255, 255, 255}
			if y < h/5+h/12 {
				c = accent
			}
			if round {
				dx, dy := float64(x-cx), float64(y-cy)
				if math.Hypot(dx, dy) < float64(h)/7 {
					c = accent
				}
			} else if y > h/2 && y < h/2+h/30 && x < w*2/3 {
				c = color.RGBA{220, 38, 38, 255}
			}
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// bdPDF writes a one-page PDF that says text.
func bdPDF(t *testing.T, path, text string) {
	t.Helper()
	stream := "BT /F1 18 Tf 72 720 Td (" + text + ") Tj ET"
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offs := make([]int, len(objs))
	for i, o := range objs {
		offs[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// bdRealServer serves /api/boards* from the real server at base and
// everything else from the faked herdr.
func bdRealServer(t *testing.T, base string) string {
	t.Helper()
	herdrURL, _ := url.Parse(hdsFakeHerdr(t))
	realURL, _ := url.Parse(base)
	mux := http.NewServeMux()
	boards := httputil.NewSingleHostReverseProxy(realURL)
	mux.Handle("/api/boards", boards)
	mux.Handle("/api/boards/", boards)
	mux.Handle("/", httputil.NewSingleHostReverseProxy(herdrURL))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return "http://" + ln.Addr().String()
}

func bdJSON(t *testing.T, method, u string, in, out any) {
	t.Helper()
	var body *bytes.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	} else {
		body = bytes.NewReader(nil)
	}
	req, _ := http.NewRequest(method, u, body)
	req.Header.Set("content-type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("%s %s: HTTP %d", method, u, res.StatusCode)
	}
	if out != nil {
		if err := json.NewDecoder(res.Body).Decode(out); err != nil {
			t.Fatal(err)
		}
	}
}

func bdFileNames(cd *bdCard) []string {
	var out []string
	for _, x := range cd.Attachments {
		out = append(out, x.Name)
	}
	sort.Strings(out)
	return out
}

func bdFilesE2E(t *testing.T, dark bool) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	scheme := "light"
	if dark {
		scheme = "dark"
	}
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	if err := api.NewClient(base).UpdateSettings(context.Background(), map[string]any{
		"onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true},
	}); err != nil {
		t.Fatal(err)
	}
	// A board of its own on the real server, auto-run off: nothing starts
	// in the fake herdr.
	var made struct {
		Board bdBoard `json:"board"`
	}
	work := t.TempDir()
	bdJSON(t, http.MethodPost, base+"/api/boards", map[string]any{"name": "Alma 0.5 " + scheme, "cwd": work}, &made)
	bdJSON(t, http.MethodPatch, base+"/api/boards/"+made.Board.ID, map[string]any{"parallel": 0}, nil)
	t.Cleanup(func() {
		req, _ := http.NewRequest(http.MethodDelete, base+"/api/boards/"+made.Board.ID, nil)
		if res, err := http.DefaultClient.Do(req); err == nil {
			res.Body.Close()
		}
	})

	dir := t.TempDir()
	login := filepath.Join(dir, "login-timeout.png")
	mock := filepath.Join(dir, "upload-mockup.png")
	spec := filepath.Join(dir, "upload-spec.pdf")
	bdShotPNG(t, login, 1440, 900, color.RGBA{226, 232, 240, 255}, color.RGBA{59, 130, 246, 255}, false)
	bdShotPNG(t, mock, 1200, 1200, color.RGBA{254, 215, 170, 255}, color.RGBA{249, 115, 22, 255}, true)
	bdPDF(t, spec, "Upload limit: 50 MB. Show the error inline under the field.")
	notes := filepath.Join(dir, "repro-notes.txt")
	_ = os.WriteFile(notes, []byte("1. Sign in\n2. Wait 31 s\n3. The request times out\n"), 0o644)

	fake := bdRealServer(t, base)
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	a.hds.foldedRead, a.hds.byWorkspace = true, true
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	tt.SetDark(dark)
	a.hdsConnect(fake)
	a.Connect(base)
	t.Cleanup(a.Close)
	e := &artE2E{a: a, tt: tt, p: p, base: base}
	e.settle(t, "connect", func() bool { return a.connected && a.threadsReady && a.hds.reg != nil })
	e.wait(t, "herdr live", func() bool {
		sel := a.hdsSelected()
		return sel.Store != nil && sel.State.Live
	})
	name := func(s string) string { return "bdf-" + scheme + "-" + s }
	away := func() { tt.Move(1270, 810) }
	click := func(s string) {
		t.Helper()
		if err := tt.Click(s); err != nil {
			t.Fatal(err)
		}
		e.idle(350 * time.Millisecond)
	}
	typeIn := func(s string) {
		tt.Type(s)
		e.drain()
		tt.Frame()
	}
	st := func() *bdState { return a.bdSt() }
	settled := func(what string, cond func() bool) {
		t.Helper()
		e.wait(t, what, func() bool { e.idle(16 * time.Millisecond); return st().inflight == 0 && cond() })
		e.idle(500 * time.Millisecond)
	}
	picsIn := func() bool {
		for path, pic := range st().pics {
			if pic.failed {
				t.Fatalf("%s didn't load", path)
			}
			if pic.src == nil {
				return false
			}
		}
		return true
	}

	click("Herdr")
	e.wait(t, "boards probed", func() bool { return st().probed })
	click("Boards")
	a.bdSelect(made.Board.ID)
	settled("board shown", func() bool { return st().cardsFor == made.Board.ID })

	// A new card with two images and a PDF, picked in the composer.
	click("Add card")
	typeIn("Fix login timeout")
	bdPickHook = func() []string { return []string{login, mock, spec} }
	t.Cleanup(func() { bdPickHook = nil })
	click("Add files")
	settled("three files up", func() bool { f := &st().addForm; return len(f.ups) == 3 && !f.uploading() })
	away()
	e.idle(300 * time.Millisecond)
	shot(t, tt, name("1-compose"))
	click("Add card")
	settled("card made", func() bool {
		id := bdFind(a, "Fix login timeout")
		return id != "" && len(st().card(id).Attachments) == 3
	})
	tt.Key(0, ui.KeyEscape)
	id := bdFind(a, "Fix login timeout")
	cd := st().card(id)
	for _, x := range cd.Attachments {
		if !filepath.IsAbs(x.Path) {
			t.Fatalf("%s: path %q isn't absolute", x.Name, x.Path)
		}
		if _, err := os.Stat(x.Path); err != nil {
			t.Fatalf("%s: %v", x.Name, err)
		}
	}
	if got := strings.Join(bdFileNames(cd), ","); got != "login-timeout.png,upload-mockup.png,upload-spec.pdf" {
		t.Fatalf("files = %s", got)
	}
	settled("thumbnails", picsIn)
	away()
	e.idle(300 * time.Millisecond)
	shot(t, tt, name("2-board"))

	// Its details: every file.
	click("Fix login timeout")
	settled("details thumbnails", picsIn)
	away()
	e.idle(400 * time.Millisecond)
	shot(t, tt, name("3-details"))

	// An image opens over the page; → goes to the next one.
	click("login-timeout.png")
	settled("preview", func() bool { return st().lbID != "" && picsIn() })
	e.idle(400 * time.Millisecond)
	shot(t, tt, name("4-preview"))
	tt.Key(0, ui.KeyRight)
	settled("next image", func() bool { return picsIn() })
	if got := st().lbShown.Name; got != "upload-mockup.png" {
		t.Fatalf("→ shows %s", got)
	}
	tt.Key(0, ui.KeyEscape)
	e.idle(400 * time.Millisecond)
	if st().lbID != "" || st().detail == "" {
		t.Fatalf("Esc: preview %q, details %q", st().lbID, st().detail)
	}

	// A file opens in its app.
	var opened string
	bdOpenHook = func(p string) { opened = p }
	t.Cleanup(func() { bdOpenHook = nil })
	click("upload-spec.pdf")
	if !strings.HasSuffix(opened, "/upload-spec.pdf") {
		t.Fatalf("opened %q", opened)
	}

	// × takes the PDF off.
	r, ok := tt.Find("upload-spec.pdf")
	if !ok {
		t.Fatal("no upload-spec.pdf in the details")
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	e.idle(300 * time.Millisecond)
	var rm *ui.Rect
	best := float32(1e9)
	for _, q := range tt.FindAll("Remove") {
		d := float32(math.Abs(float64(q.X-(r.X+r.W)))) + float32(math.Abs(float64(q.Y-r.Y)))
		if d < best {
			q := q
			rm, best = &q, d
		}
	}
	if rm == nil {
		t.Fatal("no Remove on the PDF")
	}
	tt.ClickAt(rm.X+rm.W/2, rm.Y+rm.H/2)
	settled("PDF off", func() bool { return len(st().card(id).Attachments) == 2 })

	// A screenshot pasted into the title goes on.
	shotPNG := filepath.Join(dir, "pasted.png")
	bdShotPNG(t, shotPNG, 900, 600, color.RGBA{220, 252, 231, 255}, color.RGBA{22, 163, 74, 255}, false)
	pasted, _ := os.ReadFile(shotPNG)
	of, oc, or := hdcClipFiles, c3ClipFormats, c3ClipRead
	t.Cleanup(func() { hdcClipFiles, c3ClipFormats, c3ClipRead = of, oc, or })
	hdcClipFiles = func() ([]string, error) { return nil, nil }
	c3ClipFormats = func() []transfer.Format { return []transfer.Format{transfer.PNG} }
	c3ClipRead = func(f transfer.Format) ([]byte, error) {
		if f == transfer.PNG {
			return pasted, nil
		}
		return nil, os.ErrNotExist
	}
	// The details' title field, just under its column chip (the lowest
	// "To do": the board's column header sits above it).
	var chip ui.Rect
	for _, q := range tt.FindAll("To do") {
		if q.Y > chip.Y {
			chip = q
		}
	}
	tr := ui.Rect{X: chip.X, Y: chip.Y + chip.H + 12, W: 200, H: 26}
	t.Logf("title field at %+v", tr)
	tt.ClickAt(tr.X+tr.W/2, tr.Y+tr.H/2)
	e.idle(200 * time.Millisecond)
	if st().detail != id {
		t.Fatal("a click in the Details field closed the card")
	}
	active, _ := tt.TextInputActive()
	t.Logf("text input active %v", active)
	tt.Key(ui.Cmd, ui.KeyV)
	e.idle(300 * time.Millisecond)
	t.Logf("after Cmd+V: ups %d, err %q, files %d", len(st().detForm.ups), st().detForm.err, len(st().card(id).Attachments))
	if len(st().detForm.ups) == 0 && len(st().card(id).Attachments) == 2 {
		tt.Command("paste")
		e.idle(300 * time.Millisecond)
		t.Logf("after paste command: ups %d, err %q", len(st().detForm.ups), st().detForm.err)
	}
	settled("pasted on", func() bool { return len(st().card(id).Attachments) == 3 && len(st().detForm.ups) == 0 })

	// A file dropped on the details goes on.
	if !tt.DropFiles(tr.X+tr.W/2, tr.Y+tr.H/2, notes) {
		t.Fatal("the details didn't take the drop")
	}
	settled("dropped on", func() bool { return len(st().card(id).Attachments) == 4 && len(st().detForm.ups) == 0 })
	settled("thumbnails", picsIn)
	away()
	e.idle(400 * time.Millisecond)
	shot(t, tt, name("5-edited"))

	// The server keeps what the details show.
	var got struct {
		Cards []bdCard `json:"cards"`
	}
	bdJSON(t, http.MethodGet, base+"/api/boards/"+made.Board.ID, nil, &got)
	var server *bdCard
	for i := range got.Cards {
		if got.Cards[i].ID == id {
			server = &got.Cards[i]
		}
	}
	if server == nil {
		t.Fatal("card gone from the server")
	}
	if g, w := strings.Join(bdFileNames(server), ","), "login-timeout.png,repro-notes.txt,screenshot.png,upload-mockup.png"; g != w {
		t.Fatalf("server files = %s, want %s", g, w)
	}
	tt.Key(0, ui.KeyEscape)
	e.idle(400 * time.Millisecond)
	away()
	e.idle(300 * time.Millisecond)
	shot(t, tt, name("6-board"))
}
