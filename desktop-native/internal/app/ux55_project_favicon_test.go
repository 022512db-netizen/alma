package app

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// ux55TestPNG is a w×w square in col with a transparent border.
func ux55TestPNG(w int, col color.NRGBA) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, w))
	for y := 1; y < w-1; y++ {
		for x := 1; x < w-1; x++ {
			img.SetNRGBA(x, y, col)
		}
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}

// ux55TestICO wraps entries (16-byte directory + data) into an .ico.
func ux55TestICO(ws []int, bpps []int, datas [][]byte) []byte {
	var b bytes.Buffer
	binary.Write(&b, binary.LittleEndian, []uint16{0, 1, uint16(len(datas))})
	off := 6 + 16*len(datas)
	for i, d := range datas {
		w := ws[i]
		if w == 256 {
			w = 0
		}
		b.Write([]byte{byte(w), byte(w), 0, 0})
		binary.Write(&b, binary.LittleEndian, []uint16{1, uint16(bpps[i])})
		binary.Write(&b, binary.LittleEndian, []uint32{uint32(len(d)), uint32(off)})
		off += len(d)
	}
	for _, d := range datas {
		b.Write(d)
	}
	return b.Bytes()
}

// ux55TestDIB is a w×w 32bpp bitmap entry with no alpha: the left half
// red, the right half masked out by the AND mask.
func ux55TestDIB(w int) []byte {
	var b bytes.Buffer
	binary.Write(&b, binary.LittleEndian, []uint32{40, uint32(w), uint32(2 * w)})
	binary.Write(&b, binary.LittleEndian, []uint16{1, 32})
	binary.Write(&b, binary.LittleEndian, make([]uint32, 6))
	for y := 0; y < w; y++ {
		for x := 0; x < w; x++ {
			b.Write([]byte{0, 0, 255, 0}) // BGRA, alpha 0 throughout
		}
	}
	ms := (w + 31) / 32 * 4
	for y := 0; y < w; y++ {
		row := make([]byte, ms)
		for x := w / 2; x < w; x++ {
			row[x/8] |= 0x80 >> (x % 8)
		}
		b.Write(row)
	}
	return b.Bytes()
}

func TestUx55ICO(t *testing.T) {
	small, big := ux55TestPNG(16, color.NRGBA{0, 0, 255, 255}), ux55TestPNG(32, color.NRGBA{0, 255, 0, 255})
	got, ok := ux55ICO(ux55TestICO([]int{16, 32}, []int{32, 32}, [][]byte{small, big}))
	if !ok || !bytes.Equal(got, big) {
		t.Fatalf("PNG entry: ok %v, largest %v", ok, bytes.Equal(got, big))
	}
	got, ok = ux55ICO(ux55TestICO([]int{8}, []int{32}, [][]byte{ux55TestDIB(8)}))
	if !ok {
		t.Fatal("DIB entry not read")
	}
	img, err := png.Decode(bytes.NewReader(got))
	if err != nil || img.Bounds().Dx() != 8 || img.Bounds().Dy() != 8 {
		t.Fatalf("DIB: %v %v", err, img)
	}
	if c := color.NRGBAModel.Convert(img.At(1, 3)).(color.NRGBA); c != (color.NRGBA{255, 0, 0, 255}) {
		t.Fatalf("kept half: %v", c)
	}
	if c := color.NRGBAModel.Convert(img.At(6, 3)).(color.NRGBA); c.A != 0 {
		t.Fatalf("masked half: %v", c)
	}
	if _, ok := ux55ICO([]byte("not an icon")); ok {
		t.Fatal("garbage read as an icon")
	}
	ico := "data:image/x-icon;base64," + base64.StdEncoding.EncodeToString(ux55TestICO([]int{16}, []int{32}, [][]byte{small}))
	if _, ok := pjDataImage(ico); !ok {
		t.Fatal("pjDataImage: .ico not shown")
	}
}

// Each project's tile shows its own favicon once the server finds one; a
// project without one keeps its letter.
func TestUx55SidebarFavicons(t *testing.T) {
	svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" rx="7" fill="#0f172a"/><path d="M9 22 16 9l7 13z" fill="#38bdf8"/></svg>`
	icons := map[string]string{
		"p1": "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(svg)),
		"p2": "data:image/png;base64," + base64.StdEncoding.EncodeToString(ux55TestPNG(32, color.NRGBA{249, 115, 22, 255})),
		"p3": "data:image/x-icon;base64," + base64.StdEncoding.EncodeToString(ux55TestICO([]int{32}, []int{32}, [][]byte{ux55TestPNG(32, color.NRGBA{139, 92, 246, 255})})),
	}
	var mu sync.Mutex
	serve := false
	asked := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if id, ok := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/api/workspaces/"), "/favicon"); ok {
			asked[id]++
			if u, ok := icons[id]; ok && serve {
				w.Write([]byte(`{"dataUrl":"` + u + `"}`))
				return
			}
			w.Write([]byte(`{"dataUrl":null}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	a, _ := liveApp()
	a.client = api.NewClient(srv.URL)
	a.settingsTree = map[string]any{}
	a.sidebarMode = "project"
	now := time.Now().UTC().Format(time.RFC3339)
	ws := func(id, name, path string) api.Workspace {
		return api.Workspace{ID: id, Name: name, Path: path, ShowInList: true, CreatedAt: now}
	}
	a.sb.workspaces = []api.Workspace{ws("p1", "aurora", "/src/aurora"), ws("p2", "mango-shop", "/src/mango"), ws("p3", "violet", "/src/violet"), ws("p4", "scripts", "/src/scripts")}
	a.threads = nil
	for i, w := range []string{"p1", "p1", "p2", "p3", "p4"} {
		id := "t" + itoa(i+1)
		a.threads = append(a.threads, api.Thread{ID: id, Title: []string{"Fix the hero animation", "Ship pricing page", "Cart totals round wrong", "Theme tokens", "Backup cron"}[i], WorkspaceID: &w, UpdatedAt: now})
	}
	a.current = "t1"
	a.state("t1").data = &api.ThreadWithMessages{Thread: a.threads[0]}
	for _, pass := range []string{"before", "after"} {
		mu.Lock()
		serve = pass == "after"
		mu.Unlock()
		for k := range ux55Fav {
			delete(ux55Fav, k)
		}
		for _, dark := range []bool{false, true} {
			tt := ui.NewTester(a.View, 1100, 760)
			tt.SetScale(2)
			tt.SetDark(dark)
			frames := func() {
				for i := 0; i < 20; i++ {
					tt.Advance(16 * time.Millisecond)
					tt.Frame()
				}
			}
			frames()
			deadline := time.Now().Add(3 * time.Second)
			for time.Now().Before(deadline) {
				done := true
				for _, w := range a.sb.workspaces {
					if v, ok := ux55Fav[w.ID+"\x00"+w.Path]; !ok || v == nil {
						done = false
					}
				}
				if done {
					break
				}
				time.Sleep(10 * time.Millisecond)
				frames()
			}
			frames()
			if !tt.HasText("mango-shop") {
				t.Fatalf("no project list: %v", tt.Texts())
			}
			if img := a.ux55Image(&a.sb.workspaces[0]); (img != nil) != (pass == "after") {
				t.Fatalf("%s: aurora image %v", pass, img != nil)
			}
			if pass == "after" {
				for _, i := range []int{1, 2} {
					if a.ux55Image(&a.sb.workspaces[i]) == nil {
						t.Fatalf("%s: no image", a.sb.workspaces[i].Name)
					}
				}
				if a.ux55Image(&a.sb.workspaces[3]) != nil {
					t.Fatal("scripts has no favicon, yet shows one")
				}
			}
			if dir := os.Getenv("UX55_SHOTS"); dir != "" {
				name := "ux55-" + pass
				if dark {
					name += "-dark"
				}
				f, _ := os.Create(dir + "/" + name + ".png")
				png.Encode(f, tt.Image())
				f.Close()
			}
		}
	}
	mu.Lock()
	defer mu.Unlock()
	for _, id := range []string{"p1", "p2", "p3", "p4"} {
		if asked[id] != 2 { // once per pass: the cache keeps it
			t.Fatalf("%s asked %d times", id, asked[id])
		}
	}
}
