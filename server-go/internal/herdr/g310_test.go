package herdr

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/router"
)

type g310Info struct{ mode fs.FileMode }

func (i g310Info) Name() string       { return "x" }
func (i g310Info) Size() int64        { return 0 }
func (i g310Info) Mode() fs.FileMode  { return i.mode }
func (i g310Info) ModTime() time.Time { return time.Time{} }
func (i g310Info) IsDir() bool        { return i.mode.IsDir() }
func (i g310Info) Sys() any           { return nil }

// G310: the Windows /api/herdr/file decisions, on a fake disk (every OS).
// Paths are matched as written, as Node's JS realpath keeps them.
func TestG310WinImage(t *testing.T) {
	disk := map[string]fs.FileMode{
		`C:\`: fs.ModeDir, `C:\Users`: fs.ModeDir, `C:\Users\t`: fs.ModeDir,
		`C:\Users\t\a.png`: 0, `C:\Users\t\notes.txt`: 0,
		`C:\Users\t\Library`: fs.ModeDir, `C:\Users\t\Library\x.png`: 0,
		`C:\Users\t\link`: fs.ModeSymlink, `C:\Users\t\cloud`: fs.ModeIrregular,
		`C:\Users\t\AppData`: fs.ModeDir, `C:\Users\t\AppData\Temp`: fs.ModeDir, `C:\Users\t\AppData\Temp\s.jpg`: 0,
		`C:\tmp`: fs.ModeDir, `C:\tmp\b.png`: 0,
		`C:\data`: fs.ModeDir, `C:\data\herdr`: fs.ModeDir, `C:\data\herdr\uploads`: fs.ModeDir, `C:\data\herdr\uploads\u.webp`: 0,
		`C:\data\other.png`: 0,
		`D:\`:               fs.ModeDir, `D:\tmp`: fs.ModeDir, `D:\tmp\d.png`: 0,
	}
	var walked, evaluated []string
	d := winFileDeps{
		home: `C:\Users\t`, cwd: `C:\srv`, uploads: `C:\data\herdr\uploads`,
		getenv: func(k string) string {
			if k == "TEMP" {
				return `C:\Users\t\AppData\Temp\`
			}
			return ""
		},
		lstat: func(p string) (fs.FileInfo, error) {
			walked = append(walked, p)
			for k, m := range disk {
				if strings.EqualFold(k, p) { // NTFS: any case names the file
					return g310Info{m}, nil
				}
			}
			return nil, fs.ErrNotExist
		},
		// Go's EvalSymlinks, where the walk meets a link: link leads out
		// of home, cloud is a placeholder folder that is itself.
		eval: func(p string) (string, error) {
			evaluated = append(evaluated, p)
			switch {
			case p == `C:\Users\t\link`:
				return `C:\Elsewhere`, nil
			case strings.HasPrefix(p, `C:\Users\t\link\`):
				return `C:\Elsewhere\` + p[len(`C:\Users\t\link\`):], nil
			case strings.HasPrefix(p, `C:\Users\t\cloud\`):
				return p, nil
			}
			return "", fs.ErrNotExist
		},
	}
	type answer struct {
		status int
		msg    string
		file   string
	}
	notPlace := answer{403, "not a place agents keep images", ""}
	cases := []struct {
		path string
		want answer
	}{
		{"~/a.png", answer{0, "", `C:\Users\t\a.png`}},
		{`C:/Users/t/x/../a.PNG`, answer{0, "", `C:\Users\t\a.PNG`}},
		{`c:\users\t\a.png`, notPlace}, // case-sensitive prefix, as Node
		{`C:\Users\t\AppData\Temp\s.jpg`, answer{0, "", `C:\Users\t\AppData\Temp\s.jpg`}},
		{`C:\tmp\b.png`, answer{0, "", `C:\tmp\b.png`}},
		{`D:\tmp\d.png`, notPlace}, // /tmp is on the cwd's drive
		{`C:\data\herdr\uploads\u.webp`, answer{0, "", `C:\data\herdr\uploads\u.webp`}},
		{`C:\data\other.png`, notPlace},
		{`C:\Users\t\Library\x.png`, notPlace},
		{`C:\Users\t\notes.txt`, answer{403, "only images are served", ""}},
		{`C:\Users\t\missing.png`, answer{404, "", ""}},
		{"rel.png", answer{400, "absolute path required", ""}},
		{"", answer{400, "absolute path required", ""}},
		{"1:/x.png", answer{400, "absolute path required", ""}},
		{`C:x.png`, answer{400, "absolute path required", ""}},
		{`\Users\t\a.png`, answer{0, "", `C:\Users\t\a.png`}},    // rooted: the cwd's drive
		{`C:\Users\t\a.png\`, answer{0, "", `C:\Users\t\a.png`}}, // resolve drops the separator
		{"C:\\Users\\t\\a\x00.png", answer{404, "", ""}},
		{`C:\Users\t\link\a.png`, notPlace}, // a link out of home
		{`C:\Users\t\cloud\a.png`, answer{0, "", `C:\Users\t\cloud\a.png`}},
		{`\\srv\share\a.png`, answer{404, "", ""}},
	}
	for _, c := range cases {
		a := winImage(c.path, d)
		if (answer{a.status, a.msg, a.file}) != c.want {
			t.Errorf("%q: %+v, want %+v", c.path, a, c.want)
		}
	}
	// A linked home: its realpath is where it leads.
	linked := d
	linked.home = `C:\Users\t\link`
	if a := winImage(`C:\Users\t\a.png`, linked); a.status != 403 {
		t.Errorf("linked home: %+v", a)
	}
	if a := winImage(`C:\tmp\b.png`, linked); a.status != 0 {
		t.Errorf("linked home, tmp: %+v", a)
	}
	// A UNC folder is resolved by Go, never walked with lstat.
	walked, evaluated = nil, nil
	remote := d
	remote.uploads = `\\srv\share\uploads`
	if a := winImage(`C:\tmp\b.png`, remote); a.status != 0 {
		t.Errorf("remote uploads: %+v", a)
	}
	for _, p := range walked {
		if strings.HasPrefix(p, `\\`) {
			t.Errorf("walked %q", p)
		}
	}
	if len(evaluated) != 1 || evaluated[0] != `\\srv\share\uploads` {
		t.Errorf("evaluated %q", evaluated)
	}
}

// The routes themselves on Windows, with a real temp home.
func TestG310WinFileRoute(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows only")
	}
	reg, s := setup(t)
	home, tmp := t.TempDir(), t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	t.Setenv("TEMP", tmp)
	t.Setenv("TMP", tmp)
	os.WriteFile(filepath.Join(home, "shot.PNG"), []byte("img"), 0o644)
	os.WriteFile(filepath.Join(tmp, "t.jpg"), []byte("tmp"), 0o644)
	os.MkdirAll(filepath.Join(s.dir(), "uploads"), 0o755)
	os.WriteFile(filepath.Join(s.dir(), "uploads", "u.gif"), []byte("up"), 0o644)
	os.WriteFile(filepath.Join(home, "notes.txt"), []byte("no"), 0o644)

	w := want(t, reg, "GET", "/api/herdr/file?path=~/shot.PNG", "", "", 200)
	if w.Body.String() != "img" || w.Header().Get("Content-Type") != "image/png" || w.Header().Get("Cache-Control") != "private, max-age=60" {
		t.Fatal(w.Body.String(), w.Header())
	}
	if w := want(t, reg, "GET", "/api/herdr/file?path="+filepath.Join(tmp, "t.jpg"), "", "", 200); w.Body.String() != "tmp" {
		t.Fatal(w.Body.String())
	}
	if w := want(t, reg, "HEAD", "/api/herdr/file?path="+filepath.Join(s.dir(), "uploads", "u.gif"), "", "", 200); w.Body.Len() != 0 {
		t.Fatal(w.Body.String())
	}
	want(t, reg, "GET", "/api/herdr/file?path=~/notes.txt", "", "", 403)
	want(t, reg, "GET", "/api/herdr/file?path=~/missing.png", "", "", 404)
	want(t, reg, "GET", "/api/herdr/file?path=rel.png", "", "", 400)

	// A pane's file, as the phone previews it.
	proj := t.TempDir()
	os.WriteFile(filepath.Join(proj, "img.png"), []byte("PNG"), 0o644)
	ps := &Service{PaneCwd: func(context.Context, string) (string, bool, error) { return proj, true, nil }}
	preg := router.New("")
	ps.Register(preg)
	if w := want(t, preg, "GET", "/api/herdr/files/binary?pane=p&path=img.png", "", "", 200); w.Body.String() != "PNG" || w.Header().Get("Content-Type") != "image/png" {
		t.Fatal(w.Body.String(), w.Header())
	}
	want(t, preg, "GET", "/api/herdr/files/binary?pane=p&path=..%5Cout.png", "", "", 404)
}
