//go:build windows

package turns

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// TestNativeWindowsFixture replays testdata/native_windows.json, which
// electron/tools/nativeWindows.go.test.ts records from Node's tools on
// Windows: resolve and rel give Node's paths for every spelling Go takes,
// and every Read, Write, Edit, Grep and Glob Go answers is Node's answer,
// files included. The rest must go to Node; the calls marked native must not.
func TestNativeWindowsFixture(t *testing.T) {
	raw, err := os.ReadFile("testdata/native_windows.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx struct {
		Tree      map[string]string `json:"tree"`
		PathCases []struct {
			In       string  `json:"in"`
			Root     string  `json:"root"`
			Resolved *string `json:"resolved"`
			Rel      *string `json:"rel"`
			Error    *string `json:"error"`
		} `json:"pathCases"`
		Calls []struct {
			Tool   string            `json:"tool"`
			Input  json.RawMessage   `json:"input"`
			Native bool              `json:"native"`
			Output *string           `json:"output"`
			Error  *string           `json:"error"`
			After  map[string]string `json:"after"`
		} `json:"calls"`
	}
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}
	if len(fx.PathCases) == 0 || len(fx.Calls) == 0 {
		t.Fatal("empty fixture")
	}

	// Node's base, by name: '..' and another drive's relative path carry it.
	base := filepath.Join(os.TempDir(), "alma-nw-fixture")
	os.RemoveAll(base)
	if err := os.MkdirAll(base, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(base) })
	home, _ := os.UserHomeDir()
	d2 := "C"
	if strings.EqualFold(base[:1], "C") {
		d2 = "D"
	}
	sp := winSpots{root: filepath.Join(base, "ws"), root2: filepath.Join(base, "wörk 中文"), home: home, d2: d2}
	for rel, content := range fx.Tree {
		p := filepath.Join(sp.root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	os.Mkdir(filepath.Join(sp.root, "empty"), 0o755)
	os.Mkdir(sp.root2, 0o755)

	native := 0
	for _, c := range fx.PathCases {
		root := sp.root
		if c.Root != "" {
			root = sp.fill(c.Root, false)
		}
		w := &nativeWorkspace{root: root}
		got, err := w.resolve(sp.fill(c.In, false))
		if errors.Is(err, errNativeFallback) {
			continue
		}
		if err != nil || c.Error != nil {
			t.Errorf("resolve %q (root %q): got %q, %v; Node: error %v", c.In, c.Root, got, err, c.Error)
			continue
		}
		native++
		if g := sp.unfill(jsjson.MarshalString(got)); g != *c.Resolved {
			t.Errorf("resolve %q (root %q):\n got %s\nwant %s", c.In, c.Root, g, *c.Resolved)
		}
		if g := sp.unfill(jsjson.MarshalString(w.rel(got))); g != *c.Rel {
			t.Errorf("rel %q (root %q):\n got %s\nwant %s", c.In, c.Root, g, *c.Rel)
		}
	}
	if native < len(fx.PathCases)/2 {
		t.Errorf("only %d of %d path cases in Go", native, len(fx.PathCases))
	}

	w := &nativeWorkspace{root: sp.root}
	ctx := context.Background()
	for i, c := range fx.Calls {
		v, err := jsjson.DecodeString(sp.fill(string(c.Input), true))
		if err != nil {
			t.Fatal(err)
		}
		in := v.(*jsjson.Object)
		var out any
		switch c.Tool {
		case "Read":
			out, err = w.read(in, nil)
		case "Write", "Edit":
			var p string
			if p, err = w.resolve(in.GetString("file_path")); err == nil {
				if c.Tool == "Write" {
					out, err = w.write(in, p)
				} else {
					out, err = w.edit(in, p)
				}
			}
		case "Grep":
			out, err = w.grep(ctx, in)
		case "Glob":
			out, err = w.glob(ctx, in)
		}
		name := c.Tool + " " + string(c.Input)
		switch {
		case errors.Is(err, errNativeFallback):
			if c.Native {
				t.Errorf("#%d %s: went to Node", i, name)
			}
			if c.After != nil {
				// Node ran it: take its files.
				winSyncTree(t, sp.root, c.After)
			}
			continue
		case err != nil:
			if c.Error == nil || sp.unfill(jsjson.MarshalString(err.Error())) != *c.Error {
				t.Errorf("#%d %s: error %q; Node: %v", i, name, err, winDeref(c.Error))
			}
		case c.Output == nil:
			t.Errorf("#%d %s: Go answered, Node threw %v", i, name, winDeref(c.Error))
		default:
			got := sp.unfill(jsjson.MarshalString(out))
			want := *c.Output
			if c.Tool == "Glob" || c.Tool == "Grep" {
				// fast-glob reads directories concurrently and rg searches
				// files on several threads: the order across files is not
				// fixed (as on POSIX); the set is.
				got, want = winSettleOrder(t, c.Tool, got), winSettleOrder(t, c.Tool, want)
			}
			if got != want {
				t.Errorf("#%d %s:\n got %s\nwant %s", i, name, got, want)
			}
		}
		if c.After != nil {
			if got := winSnapshot(t, sp.root); !reflect.DeepEqual(got, c.After) {
				t.Errorf("#%d %s: files\n got %v\nwant %v", i, name, got, c.After)
			}
		}
	}
}

func winDeref(s *string) string {
	if s == nil {
		return "<none>"
	}
	return *s
}

type winSpots struct{ root, root2, home, d2 string }

// fill puts the paths in for the placeholders; in JSON text, escaped.
func (sp winSpots) fill(s string, isJSON bool) string {
	esc := func(v string) string { m := jsjson.MarshalString(v); return m[1 : len(m)-1] }
	put := func(s, k, v string) string {
		if isJSON {
			v = esc(v)
		}
		return strings.ReplaceAll(s, k, v)
	}
	msys := "/" + strings.ToLower(sp.root[:1]) + "/" + strings.ReplaceAll(sp.root[3:], `\`, "/")
	s = put(s, "{ROOT}", strings.ToUpper(sp.root))
	s = put(s, "{rootfwd}", strings.ReplaceAll(sp.root, `\`, "/"))
	s = put(s, "{msysroot}", msys)
	s = put(s, "{root2}", sp.root2)
	s = put(s, "{root}", sp.root)
	return put(s, "{d2}", sp.d2)
}

var winTimeRe = regexp.MustCompile(`"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z"`)

func (sp winSpots) unfill(s string) string {
	esc := func(v string) string { m := jsjson.MarshalString(v); return m[1 : len(m)-1] }
	s = strings.ReplaceAll(s, esc(sp.root2), "{root2}")
	s = strings.ReplaceAll(s, esc(sp.root), "{root}")
	s = strings.ReplaceAll(s, esc(sp.home), "{home}")
	return winTimeRe.ReplaceAllString(s, `"<time>"`)
}

// winSettleOrder is the Node test's settleOrder.
func winSettleOrder(t *testing.T, tool, s string) string {
	v, err := jsjson.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	o := v.(*jsjson.Object)
	byFile := func(k, f string) {
		if l, ok := o.Get(k); ok {
			if list, ok := l.([]any); ok {
				sort.SliceStable(list, func(a, b int) bool {
					return list[a].(*jsjson.Object).GetString(f) < list[b].(*jsjson.Object).GetString(f)
				})
			}
		}
	}
	switch tool {
	case "Glob":
		byFile("matches", "path")
	case "Grep":
		if l, ok := o.Get("files"); ok {
			if list, ok := l.([]any); ok {
				sort.SliceStable(list, func(a, b int) bool { return list[a].(string) < list[b].(string) })
			}
		}
		byFile("counts", "file")
		byFile("matches", "file")
		if r, ok := o.Get("rawOutput"); ok {
			if raw, ok := r.(string); ok {
				lines := strings.Split(raw, "\n")
				sort.Strings(lines)
				o.Set("rawOutput", strings.Join(lines, "\n"))
			}
		}
	}
	return jsjson.MarshalString(o)
}

func winSnapshot(t *testing.T, root string) map[string]string {
	out := map[string]string{}
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		r, _ := filepath.Rel(root, p)
		out[filepath.ToSlash(r)] = string(b)
		return nil
	})
	return out
}

func winSyncTree(t *testing.T, root string, want map[string]string) {
	for rel := range winSnapshot(t, root) {
		if _, ok := want[rel]; !ok {
			os.Remove(filepath.Join(root, filepath.FromSlash(rel)))
		}
	}
	for rel, content := range want {
		p := filepath.Join(root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
