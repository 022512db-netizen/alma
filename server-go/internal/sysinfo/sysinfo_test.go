package sysinfo

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func fake(goos string, load float64) Machine {
	return Machine{
		Cores:    func() int { return 8 },
		Load1:    func() float64 { return load },
		TotalMem: func() uint64 { return 16 << 30 },
		FreeMem:  func() uint64 { return 4 << 30 },
		Hostname: func() (string, error) { return "studio.local", nil },
		GOOS:     goos,
	}
}

func TestGet(t *testing.T) {
	var asked atomic.Int32
	now := time.Unix(1000, 0)
	p := &Probe{Has: func(bin string) bool { asked.Add(1); return bin == "go" || bin == "python3" }, Now: func() time.Time { return now }}
	got := Get(fake("darwin", 2), p, "")
	b, _ := json.Marshal(got)
	want := `{"label":"studio","cores":8,"load":0.25,"memUsed":12884901888,"memTotal":17179869184,"tools":["go","python"]}`
	if string(b) != want {
		t.Fatal(string(b))
	}
	// The device name when there is one; load kept within 0..1; Windows 0.3.
	if g := Get(fake("linux", 40), p, "My Mac"); g.Label != "My Mac" || g.Load != 1 {
		t.Fatal(g)
	}
	if g := Get(fake("windows", 40), p, "x"); g.Load != 0.3 {
		t.Fatal(g)
	}
	if g := Get(fake("linux", -1), p, "x"); g.Load != 0 {
		t.Fatal(g)
	}
	// Toolchains kept ten minutes.
	if asked.Load() != 6 {
		t.Fatal(asked.Load())
	}
	now = now.Add(10 * time.Minute)
	Get(fake("darwin", 0), p, "x")
	if asked.Load() != 12 {
		t.Fatal(asked.Load())
	}
	// No tools: an empty list, never null.
	none := Get(fake("darwin", 0), &Probe{Has: func(string) bool { return false }}, "x")
	if b, _ := json.Marshal(none.Tools); string(b) != "[]" {
		t.Fatal(string(b))
	}
	// No cores reported counts as one.
	m := fake("linux", 0.5)
	m.Cores = func() int { return 0 }
	if g := Get(m, p, "x"); g.Cores != 1 || g.Load != 0.5 {
		t.Fatal(g)
	}
}

func TestLocal(t *testing.T) {
	m := Local()
	if m.Cores() < 1 {
		t.Fatal("cores")
	}
	if runtime.GOOS == "darwin" || runtime.GOOS == "linux" || runtime.GOOS == "windows" {
		total, free := m.TotalMem(), m.FreeMem()
		if total == 0 || free == 0 || free > total {
			t.Fatal(total, free)
		}
	}
	if l := m.Load1(); l < 0 {
		t.Fatal(l)
	}
}

func TestMirrorsNode(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	b, err := os.ReadFile(filepath.Join(filepath.Dir(file), "../../../electron/legion/sysinfo.ts"))
	if err != nil {
		t.Skip(err)
	}
	src := string(b)
	for _, line := range []string{
		"['go', 'go'],\n    ['node', 'node'],\n    ['xcode', 'xcodebuild'],\n    ['gradle', 'gradle'],\n    ['rust', 'cargo'],\n    ['python', 'python3'],",
		"const args = process.platform === 'win32' ? [bin] : ['-lc', `command -v ${bin}`];",
		"execFile(cmd, args, { timeout: 4000, windowsHide: true }, err => resolve(!err));",
		"if (cached && Date.now() - cached.at < 10 * 60_000) return cached.tools;",
		"const cores = os.cpus().length || 1;",
		"label: label || os.hostname().replace(/\\.local$/, ''),",
		"load: Math.max(0, Math.min(1, process.platform === 'win32' ? 0.3 : l1 / cores)),",
		"memUsed: total - os.freemem(),",
	} {
		if !strings.Contains(src, line) {
			t.Errorf("sysinfo.ts no longer has %q", line)
		}
	}
}
