package projecticon

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
)

func best(files []string, project string) string {
	if r := RankIconPaths(files, project, 1); len(r) > 0 {
		return r[0].Rel
	}
	return ""
}

func ranked(rel, project string) bool { _, ok := RankIconPath(rel, project); return ok }

func TestRankIconPath(t *testing.T) {
	// Takes app icons, logos and favicons, and nothing else.
	if ranked("README.md", "x") || ranked("docs/screenshot.png", "x") {
		t.Fatal("not a logo")
	}
	for _, p := range []string{"public/favicon.ico", "logo.svg", "build/icon.png"} {
		if !ranked(p, "x") {
			t.Fatal(p)
		}
	}
	// Never looks in tests, vendored code or dependencies.
	for _, p := range []string{"node_modules/pkg/logo.png", "test/fixtures/logo.png", "vendor/x/icon.png", "third_party/mygo/logo.svg", "examples/demo/favicon.ico", ".cache/icon.png"} {
		if ranked(p, "x") {
			t.Fatal(p)
		}
	}
	// Skips an icon set's pictures of other things.
	if ranked("src/assets/icons/github.svg", "myapp") || !ranked("src/assets/icons/myapp.svg", "myapp") {
		t.Fatal("icon set")
	}
	for _, c := range []struct {
		files   []string
		project string
		want    string
	}{
		// The app icon over a favicon, a near one over a deep one.
		{[]string{"public/favicon.ico", "ios/App/Assets.xcassets/AppIcon.appiconset/AppIcon-1024.png"}, "app", "ios/App/Assets.xcassets/AppIcon.appiconset/AppIcon-1024.png"},
		{[]string{"build/icon.png", "packages/ui/src/components/brand/icon.png"}, "app", "build/icon.png"},
		{[]string{"site/public/favicon.png", "build/windows/icon-256.png", "build/windows/icon-16.png"}, "app", "build/windows/icon-256.png"},
		// A picture named for the project.
		{[]string{"public/AppIcons/alma.png", "desktop/resources/icon.png"}, "alma", "public/AppIcons/alma.png"},
		{[]string{"docs/assets/moejs-logo.svg", "docs/assets/banner.png"}, "moejs", "docs/assets/moejs-logo.svg"},
		// A browser extension's sized icons.
		{[]string{"extension/icons/16.png", "extension/icons/128.png", "store/marquee-1400x560.png"}, "app", "extension/icons/128.png"},
		// The mark over a wordmark.
		{[]string{"logo-wordmark.svg", "logo-mark.svg"}, "app", "logo-mark.svg"},
	} {
		if got := best(c.files, c.project); got != c.want {
			t.Errorf("%v: %q, want %q", c.files, got, c.want)
		}
	}
	if stem("icon-256@2x.png") != "icon" || stem("Logo_Dark.SVG") != "logo" {
		t.Fatal(stem("icon-256@2x.png"), stem("Logo_Dark.SVG"))
	}
	if !tooWide("/", "") || !tooWide(`C:\`, "") || !tooWide("/Users/me", "/Users/me/") || !tooWide("/Users", "/Users/me") || tooWide("/Users/me/code", "/Users/me") {
		t.Fatal("tooWide")
	}
}

// gitEnv is a sandboxed git: no system or user config.
func gitEnv(t *testing.T) []string {
	home := t.TempDir()
	if r, err := filepath.EvalSymlinks(home); err == nil {
		home = r
	}
	empty := filepath.Join(home, "gitconfig")
	os.WriteFile(empty, nil, 0o644)
	return []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + empty}
}

func solid(w, h int, c color.NRGBA) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, c.A
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}

var green = color.NRGBA{0x33, 0xaa, 0x77, 255}

func project(t *testing.T, env []string, files map[string][]byte, gitInit bool) string {
	root := t.TempDir()
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	for rel, data := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if gitInit {
		cmd := exec.Command("git", "init", "-q")
		cmd.Dir, cmd.Env = root, env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
	}
	return root
}

func ihdr(t *testing.T, b []byte) (int, int) {
	t.Helper()
	if len(b) < 24 || !bytes.HasPrefix(b, pngMagic) {
		t.Fatal("not a png")
	}
	return int(binary.BigEndian.Uint32(b[16:])), int(binary.BigEndian.Uint32(b[20:]))
}

func TestFind(t *testing.T) {
	env := gitEnv(t)
	local := Local{Env: env, Home: func() string { return t.TempDir() }}
	// The best candidate, drawn as a small square PNG.
	root := project(t, env, map[string][]byte{"build/icon.png": solid(512, 512, green), "public/favicon.png": solid(16, 16, green)}, true)
	icon := Find(root, local)
	if icon == nil || icon.File != "build/icon.png" {
		t.Fatal(icon)
	}
	if w, h := ihdr(t, icon.PNG); w != IconPx || h != IconPx {
		t.Fatal(w, h)
	}
	// An SVG logo.
	root = project(t, env, map[string][]byte{"logo.svg": []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><circle cx="5" cy="5" r="5" fill="#e33"/></svg>`)}, true)
	if icon := Find(root, local); icon == nil || icon.File != "logo.svg" {
		t.Fatal(icon)
	} else {
		img, err := png.Decode(bytes.NewReader(icon.PNG))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, _, a := img.At(48, 48).RGBA(); a == 0 {
			t.Fatal("the circle isn't drawn")
		}
		if _, _, _, a := img.At(1, 1).RGBA(); a != 0 {
			t.Fatal("the corner is painted")
		}
	}
	// A wide banner sinks below a square icon.
	root = project(t, env, map[string][]byte{"logo.png": solid(800, 200, green), "assets/icon.png": solid(256, 256, green)}, true)
	if icon := Find(root, local); icon == nil || icon.File != "assets/icon.png" {
		t.Fatal(icon)
	}
	// Nothing in a folder without a logo; a look without git.
	if icon := Find(project(t, env, map[string][]byte{"docs/screenshot.png": solid(100, 100, green)}, true), local); icon != nil {
		t.Fatal(icon.File)
	}
	if icon := Find(project(t, env, map[string][]byte{"public/favicon.png": solid(64, 64, green)}, false), local); icon == nil || icon.File != "public/favicon.png" {
		t.Fatal(icon)
	}
	// An image that does not decode is skipped.
	root = project(t, env, map[string][]byte{"logo.png": []byte("not a png"), "build/icon.png": solid(128, 128, green)}, true)
	if icon := Find(root, local); icon == nil || icon.File != "build/icon.png" {
		t.Fatal(icon)
	}
	// A black mark on nothing sinks below a full icon of the same rank.
	mark := image.NewNRGBA(image.Rect(0, 0, 128, 128))
	for y := 32; y < 96; y++ {
		for x := 32; x < 96; x++ {
			mark.SetNRGBA(x, y, color.NRGBA{0, 0, 0, 255})
		}
	}
	var mb bytes.Buffer
	png.Encode(&mb, mark)
	root = project(t, env, map[string][]byte{"assets/logo.png": mb.Bytes(), "assets/icon.png": solid(128, 128, green)}, true)
	if icon := Find(root, local); icon == nil || icon.File != "assets/icon.png" {
		t.Fatal(icon)
	}
}

// ico is an .ico of one entry.
func ico(entry []byte, w int) []byte {
	var b bytes.Buffer
	binary.Write(&b, binary.LittleEndian, []uint16{0, 1, 1})
	b.Write([]byte{byte(w), byte(w), 0, 0})
	binary.Write(&b, binary.LittleEndian, []uint16{1, 32})
	binary.Write(&b, binary.LittleEndian, []uint32{uint32(len(entry)), 22})
	b.Write(entry)
	return b.Bytes()
}

func TestIco(t *testing.T) {
	// A PNG entry is taken as it is.
	p := solid(64, 64, green)
	if got := icoPNG(ico(p, 64)); !bytes.Equal(got, p) {
		t.Fatal("png entry")
	}
	// A 32-bit bitmap entry, bottom up: its top row red, the rest clear.
	const n = 4
	var d bytes.Buffer
	binary.Write(&d, binary.LittleEndian, []uint32{40, n, 2 * n})
	binary.Write(&d, binary.LittleEndian, []uint16{1, 32})
	binary.Write(&d, binary.LittleEndian, []uint32{0, 0, 0, 0, 0, 0})
	for y := range n {
		for range n {
			if y == n-1 {
				d.Write([]byte{0, 0, 255, 255})
			} else {
				d.Write([]byte{0, 0, 0, 0})
			}
		}
	}
	d.Write(make([]byte, 4*n)) // the AND mask
	b := ico(d.Bytes(), n)
	if icoPNG(b) != nil {
		t.Fatal("no png entry")
	}
	pic, ok := decode(b, false)
	if !ok || pic.w != n || pic.h != n {
		t.Fatal(pic, ok)
	}
	if c := color.NRGBAModel.Convert(pic.raster.At(0, 0)).(color.NRGBA); c != (color.NRGBA{255, 0, 0, 255}) {
		t.Fatal(c)
	}
	if _, _, _, a := pic.raster.At(0, n-1).RGBA(); a != 0 {
		t.Fatal("bottom row painted")
	}
}

type fakeFiles struct{ tag string }

func (f fakeFiles) Root(cwd string) (string, bool)  { return cwd, true }
func (f fakeFiles) Images(string) ([]string, error) { return nil, nil }
func (f fakeFiles) Read(string, string) []byte      { return nil }

func TestIcons(t *testing.T) {
	env := gitEnv(t)
	root := t.TempDir()
	a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
	os.MkdirAll(filepath.Join(a, "src"), 0o755)
	os.MkdirAll(b, 0o755)
	cmd := exec.Command("git", "init", "-q")
	cmd.Dir, cmd.Env = a, env
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	var mu sync.Mutex
	var looked []string
	icons := &Icons{
		Find: func(dir string, _ Files) *Icon {
			mu.Lock()
			looked = append(looked, filepath.Base(dir))
			mu.Unlock()
			if filepath.Base(dir) == "a" {
				return &Icon{PNG: []byte("A"), File: "icon.png"}
			}
			return nil
		},
		FilesOn: func(m string) Files {
			if m != "" {
				return nil
			}
			return Local{Env: env, Home: func() string { return t.TempDir() }}
		},
	}
	out := icons.ForPanes([]PaneSpace{{Workspace: "w1", Cwd: a}, {Workspace: "w1", Cwd: filepath.Join(a, "src")}, {Workspace: "w2", Cwd: b}})
	if len(out) != 1 || out[0].Workspace != "w1" || out[0].URL != "data:image/png;base64,"+base64.StdEncoding.EncodeToString([]byte("A")) {
		t.Fatal(out)
	}
	icons.ForPanes([]PaneSpace{{Workspace: "w1", Cwd: a}})
	slices.Sort(looked)
	if !slices.Equal(looked, []string{"a", "b"}) {
		t.Fatal(looked)
	}

	// Each machine is asked about its own folders, none about one it can't read.
	icons = &Icons{
		Find: func(root string, files Files) *Icon {
			return &Icon{PNG: []byte(files.(fakeFiles).tag + ":" + root), File: "icon.png"}
		},
		FilesOn: func(m string) Files {
			switch m {
			case "win":
				return nil
			case "":
				return fakeFiles{"here"}
			}
			return fakeFiles{m}
		},
	}
	got := map[string]string{}
	for _, e := range icons.ForPanes([]PaneSpace{{Workspace: "w1", Cwd: "/p/app"}, {Workspace: "w2", Cwd: "/p/app", Machine: "box"}, {Workspace: "w3", Cwd: "/p/app", Machine: "win"}}) {
		raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(e.URL, "data:image/png;base64,"))
		got[e.Workspace] = string(raw)
	}
	if len(got) != 2 || got["w1"] != "here:/p/app" || got["w2"] != "box:/p/app" {
		t.Fatal(got)
	}
}

// shellExec is machine.exec played by a shell here, in a sandbox home.
func shellExec(t *testing.T, env []string, lines *[]string) Exec {
	return func(_ string, line string, _ int) (int, []byte, error) {
		*lines = append(*lines, line)
		cmd := exec.Command("sh", "-c", line)
		cmd.Env = env
		out, err := cmd.Output()
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode(), out, nil
		}
		if err != nil {
			return 1, out, nil
		}
		return 0, out, nil
	}
}

func TestMachineFiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("machine.exec is a POSIX shell")
	}
	env := gitEnv(t)
	var lines []string
	files := Machine{Exec: shellExec(t, env, &lines), Machine: "box"}
	orange := color.NRGBA{0xcc, 0x55, 0x22, 255}
	root := project(t, env, map[string][]byte{"build/icon.png": solid(256, 256, orange), "public/favicon.png": solid(16, 16, orange), "node_modules/x/logo.png": solid(64, 64, orange), "src/a.ts": {}}, true)
	if r, ok := files.Root(filepath.Join(root, "src")); !ok || r != root {
		t.Fatal(r, ok)
	}
	imgs, _ := files.Images(root)
	slices.Sort(imgs)
	if !slices.Equal(imgs, []string{"build/icon.png", "node_modules/x/logo.png", "public/favicon.png"}) {
		t.Fatal(imgs)
	}
	icon := Find(root, files)
	if icon == nil || icon.File != "build/icon.png" {
		t.Fatal(icon)
	}
	if w, _ := ihdr(t, icon.PNG); w != IconPx {
		t.Fatal(w)
	}
	if icon := Find(root, Local{Env: env}); icon == nil || icon.File != "build/icon.png" {
		t.Fatal(icon)
	}

	// Without git: past hidden folders and dependencies.
	root = project(t, env, map[string][]byte{"assets/logo.png": solid(128, 128, orange), ".cache/icon.png": solid(128, 128, orange), "node_modules/y/icon.png": solid(128, 128, orange)}, false)
	if imgs, _ := files.Images(root); !slices.Equal(imgs, []string{"assets/logo.png"}) {
		t.Fatal(imgs)
	}
	if icon := Find(root, files); icon == nil || icon.File != "assets/logo.png" {
		t.Fatal(icon)
	}

	// Nothing for a folder that is gone, home, or a file not there.
	if _, ok := files.Root("/nonexistent/folder"); ok {
		t.Fatal("gone")
	}
	home := ""
	for _, e := range env {
		if h, ok := strings.CutPrefix(e, "HOME="); ok {
			home = h
		}
	}
	if r, err := filepath.EvalSymlinks(home); err == nil {
		home = r
	}
	if _, ok := files.Root(home); ok {
		t.Fatal("home")
	}
	if files.Read("/nonexistent", "logo.png") != nil {
		t.Fatal("read")
	}
}

func TestMirrorsNode(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	b, err := os.ReadFile(filepath.Join(filepath.Dir(file), "../../../electron/herdr/project-icon.ts"))
	if err != nil {
		t.Skip(err)
	}
	src := string(b)
	for _, line := range []string{
		"export const ICON_PX = 96;",
		"const IMAGE = /\\.(png|svg|ico|jpe?g|webp)$/i;",
		"/^(node_modules|vendor|vendors|third_party|third-party|thirdparty|deps|external|pods|carthage|\\.git|\\.next|\\.nuxt|\\.svelte-kit|\\.turbo|\\.cache|dist|out|target|coverage|deriveddata|tmp|temp|__fixtures__|fixtures?|testdata|test|tests|__tests__|e2e|spec|specs|__snapshots__|snapshots|mocks?|__mocks__|examples?|samples?|demos?|screenshots?|playground|benchmarks?|locales?|i18n|emoji|emojis|flags|avatars?|stickers?|wallpapers?|backgrounds?|textures?|sprites?|fonts?|node|site-packages|\\.venv|venv)$/;",
		"const ART_DIR = /^(public|static|assets|asset|build|buildresources|resources|res|app|images|image|img|imgs|media|branding|brand|logo|logos|icon|icons|art|artwork|\\.github|docs|doc|web|www|site|src-tauri|electron)$/;",
		".replace(/[-_.]?(\\d+x\\d+|\\d{2,4}(px)?|x?x?x?hdpi|mdpi|ldpi|dark|light|white|black|color|colour|mono|default|round|rounded|square|filled|transparent|bg|nobg|original|full|large|small)$/g, '')",
		".replace(/[-_.]?(\\d+x\\d+|\\d{2,4}(px)?|dark|light|white|black|color|colour|mono|default|round|rounded|square|filled|transparent)$/g, '');",
		"if (inAppIconSet) score = 92 + (/^(app)?icon/.test(s) ? 2 : 0) - (/(dark|tinted)/.test(file.toLowerCase()) ? 2 : 0);",
		"else if (inIconComposer) score = names.some(n => s.includes(n)) ? 90 : 84;",
		"else if (/^app[-_ ]?icon$/.test(s)) score = 90;",
		"else if (names.includes(s)) score = 86;",
		"else if (s === 'logo' || /^logo[-_ ]?(mark|icon|symbol|square|only)$/.test(s) || /^(mark|symbol)$/.test(s)) score = 85;",
		"else if (s === 'icon' || s === 'app' || /^icon[-_ ]?(only|mark)$/.test(s)) score = 82;",
		"else if (inMipmap && /^ic_launcher$/.test(s)) score = 80;",
		"else if (s === 'favicon' || s === 'apple-touch-icon' || /^android-chrome$/.test(s)) score = 72;",
		"else if (/^logo[-_ ]/.test(s) && !/(text|word|type|full|horizontal|banner|wide|long|name|lockup)/.test(s)) score = 66;",
		"else if (names.some(n => s.startsWith(n)) && /(icon|logo)/.test(s)) score = 70;",
		"else if (/^ic_launcher_foreground$/.test(s)) score = 55;",
		"else if (inIconsDir && /^(icon)?[-_]?$/.test(s) && /\\d{2,4}/.test(file)) score = 82;",
		"if (inIconsDir && !inAppIconSet && score < 82 && !names.some(n => s.includes(n))) return null;",
		"score -= Math.max(0, depth - 1) * 3;",
		"else if (ART_DIR.test(dirs[0]) || dirs.some(d => d === 'src-tauri' || d === 'build')) score += 4;",
		"score += px >= 512 ? 2 : px >= 128 ? 1 : px < 48 ? -3 : 0;",
		"const MAX_BYTES = 8 * 1024 * 1024;",
		"const IMAGE_GLOBS = ['*.png', '*.svg', '*.ico', '*.jpg', '*.jpeg', '*.webp', '*.PNG', '*.SVG'];",
		"if (out.length > 4000 || depth > 4) return;",
		"`find . -maxdepth 5 \\\\( -name node_modules -o -name '.*' ! -name . \\\\) -prune -o -type f \\\\( ${names} \\\\) -print0 2>/dev/null | head -c 1048576`;",
		"const r = await exec(machine, `[ -f ${f} ] && [ $(wc -c < ${f}) -le ${MAX_BYTES} ] || exit 3; cat ${f}`, 20);",
		"if (aspect > 1.6) score -= 40;\n    else if (aspect > 1.2) score -= 12;",
		"if (edge < 32) score -= 14;\n        else if (edge < 64) score -= 6;\n        else if (edge >= 256) score += 2;",
		"if (opaque < (ICON_PX * ICON_PX) / 50) return null;",
		"if ((lum < 0.18 || lum > 0.88) && spread < 0.12) score -= 10;",
		"if (best && c.score + 2 < best.score) break;",
		"const KEEP_MS = 10 * 60_000;",
		"const top = [...counts.values()].sort((a, b) => b.n - a.n || a.root.length - b.root.length)[0];",
	} {
		if !strings.Contains(src, line) {
			t.Errorf("project-icon.ts no longer has %q", line)
		}
	}
}
