package herdrtranscript

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestGolden runs every case in testdata/cases.json and compares each line
// to testdata/golden.jsonl, which electron/herdr/transcript.golden.test.ts
// writes from the TypeScript reader (HERDR_GOLDEN_UPDATE=1).
func TestGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonx.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	cases, _ := get(doc, "cases").([]any)
	goldenRaw, err := os.ReadFile("testdata/golden.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	golden := strings.Split(strings.TrimSuffix(string(goldenRaw), "\n"), "\n")
	if len(golden) != len(cases) {
		t.Fatalf("golden has %d lines, cases.json %d", len(golden), len(cases))
	}

	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	esc := strings.Trim(jsonx.MarshalString(dir), `"`)
	padded := padDir(t, esc)
	copyFixtures(t, "testdata/fixtures", dir, padded)
	images := NewImageStore(filepath.Join(dir, "images"))

	for i, c := range cases {
		name, _ := get(c, "name").(string)
		out, err := runCase(dir, images, c)
		if get(c, "unsure") == true {
			// Node answers these; the port must say it does not.
			if !errors.Is(err, ErrUnsure) {
				t.Errorf("%s: want ErrUnsure, got %v", name, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		line := jsonx.NewObject()
		line.Set("name", name)
		line.Set("out", out)
		got := strings.ReplaceAll(strings.ReplaceAll(jsonx.MarshalString(line), padded, "@DIR@"), esc, "@DIR@")
		if got != golden[i] {
			at := 0
			for at < len(got) && at < len(golden[i]) && got[at] == golden[i][at] {
				at++
			}
			from := max(0, at-200)
			t.Errorf("%s, from byte %d:\n got  %s\n want %s", name, from, clip(got, from), clip(golden[i], from))
		}
	}
}

// padDir is the runner's padDir: the folder as fixtures spell it, padded
// with "/." to one length so file sizes and offsets match the golden.
func padDir(t *testing.T, esc string) string {
	const padded = 240
	if len(esc) > padded-2 {
		t.Fatalf("temp folder too long: %s", esc)
	}
	out := esc
	if (padded-len(out))%2 == 1 {
		out += "/"
	}
	for len(out) < padded {
		out += "/."
	}
	return out
}

func clip(s string, from int) string {
	return s[from:min(len(s), from+500)]
}

func copyFixtures(t *testing.T, from, to, esc string) {
	t.Helper()
	err := filepath.Walk(from, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		dst := filepath.Join(to, rel)
		if info.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, bytes.ReplaceAll(b, []byte("@DIR@"), []byte(esc)), 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func num(v any, def float64) float64 {
	if f, ok := v.(float64); ok {
		return f
	}
	return def
}

func relPath(dir string, v any) string {
	s, ok := v.(string)
	if !ok {
		return ""
	}
	return filepath.Join(dir, filepath.FromSlash(s))
}

// lineOffset is the runner's `line:N`: where line N (from 0) starts.
func lineOffset(file string, since any) int64 {
	s, ok := since.(string)
	if !ok {
		return int64(num(since, 0))
	}
	n, _ := strconv.Atoi(strings.TrimPrefix(s, "line:"))
	b, _ := os.ReadFile(file)
	at := 0
	for i := 0; i < n; i++ {
		at += bytes.IndexByte(b[at:], '\n') + 1
	}
	return int64(at)
}

func envOf(v any) map[string]string {
	m := map[string]string{}
	if o, ok := jsonx.AsObject(v); ok {
		for _, k := range o.Keys() {
			s, _ := o.Val(k).(string)
			m[k] = s
		}
	}
	return m
}

func strPtr(v any) *string {
	if s, ok := v.(string); ok {
		return &s
	}
	return nil
}

func pageJS(p *Page) any {
	if p == nil {
		return nil
	}
	return p.JS()
}

func fromJS(items []*Item, offset int64) *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("items", ItemsJS(items))
	o.Set("offset", offset)
	return o
}

func runCase(dir string, images *ImageStore, c any) (any, error) {
	file := relPath(dir, get(c, "file"))
	format, _ := get(c, "format").(string)
	tr := func() *Transcript {
		return &Transcript{Path: file, Format: format, Sidechain: get(c, "sidechain") == true, Images: images}
	}
	switch op, _ := get(c, "op").(string); op {
	case "before":
		p, err := tr().ReadBefore(int64(num(get(c, "end"), -1)), int(num(get(c, "want"), 60)))
		return pageJS(p), err
	case "since":
		p, err := tr().ReadSince(lineOffset(file, get(c, "since")), int(num(get(c, "max"), 2000)), int64(num(get(c, "maxBytes"), 32*mb)))
		return pageJS(p), err
	case "from":
		items, next, err := tr().ReadFrom(int64(num(get(c, "offset"), 0)), map[string]*Item{})
		return fromJS(items, next), err
	case "follow":
		full, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		cuts, _ := get(c, "cuts").([]any)
		cuts = append(cuts, float64(len(full)))
		tools := map[string]*Item{}
		reader := tr()
		var offset int64
		var steps []any
		for _, cut := range cuts {
			n := min(int(num(cut, 0)), len(full))
			if err := os.WriteFile(file, full[:n], 0o644); err != nil {
				return nil, err
			}
			items, next, err := reader.ReadFrom(offset, tools)
			if err != nil {
				return nil, err
			}
			offset = next
			// Written now: a later step attaches results to these items.
			v, _ := jsonx.Parse(jsonx.Marshal(fromJS(items, next)))
			steps = append(steps, v)
		}
		return steps, nil
	case "queue":
		q, err := tr().PendingQueue()
		return QueueJS(q), err
	case "settings":
		s, err := tr().AgentSettings()
		if err != nil {
			return nil, err
		}
		return s.JS(nil), nil
	case "settle":
		if m, ok := jsonx.AsObject(get(c, "mtimes")); ok {
			for _, k := range m.Keys() {
				when := time.Now().Add(-time.Duration(num(m.Val(k), 0)) * time.Second)
				if err := os.Chtimes(relPath(dir, k), when, when); err != nil {
					return nil, err
				}
			}
		}
		p, err := tr().ReadBefore(-1, 400)
		if err != nil {
			return nil, err
		}
		settled, err := SettleBackgroundSubagents(file, p.Items, time.Now())
		if err != nil {
			return nil, err
		}
		ids := []any{}
		for _, it := range settled {
			ids = append(ids, it.Tool.ID())
		}
		o := jsonx.NewObject()
		o.Set("settled", ids)
		o.Set("items", ItemsJS(p.Items))
		return o, nil
	case "subagent":
		tool, _ := get(c, "tool").(string)
		agent, err := FindClaudeSubagent(file, tool)
		if err != nil {
			return nil, err
		}
		if agent == nil {
			o := jsonx.NewObject()
			o.Set("error", "subagent_not_found")
			return o, nil
		}
		sub := &Transcript{Path: agent.File, Sidechain: true, Images: images}
		p, err := sub.ReadBefore(int64(num(get(c, "before"), -1)), int(num(get(c, "limit"), 200)))
		if err != nil {
			return nil, err
		}
		o := jsonx.NewObject()
		o.Set("agent", agent.JS())
		o.Set("page", p.JS())
		return o, nil
	case "models":
		layers := SettingsLayers(relPath(dir, get(c, "config")), relPath(dir, get(c, "project")), relPath(dir, get(c, "managed")))
		m, err := ModelConfigOf(envOf(get(c, "env")), layers, strPtr(get(c, "argv")), strPtr(get(c, "effort")))
		if err != nil || m == nil {
			return nil, err
		}
		return m.JS(), nil
	case "modelsInline":
		layers, _ := get(c, "layers").([]any)
		m, err := ModelConfigOf(envOf(get(c, "env")), layers, strPtr(get(c, "argv")), strPtr(get(c, "effort")))
		if err != nil || m == nil {
			return nil, err
		}
		return m.JS(), nil
	case "procline":
		line, _ := get(c, "line").(string)
		return ParseProcessLine(line).JS(), nil
	case "procfiles":
		env, _ := get(c, "environ").(string)
		cmd, _ := get(c, "cmdline").(string)
		return ParseProcFiles(env, cmd).JS(), nil
	case "configdir":
		p, _ := get(c, "path").(string)
		d := ConfigDirOfTranscript(p)
		if d == "" {
			return nil, nil
		}
		if runtime.GOOS == "windows" {
			// path.dirname keeps the separators it is given.
			d = filepath.ToSlash(d)
		}
		return d, nil
	case "summary":
		name, _ := get(c, "tool").(string)
		return ToolSummary(name, get(c, "input")), nil
	case "agyBranch":
		offsets, _ := get(c, "offsets").([]any)
		after := []any{}
		for _, o := range offsets {
			v, err := tr().AgyRewindAfter(lineOffset(file, o))
			if err != nil {
				return nil, err
			}
			after = append(after, v)
		}
		branch, err := tr().AgyBranch()
		o := jsonx.NewObject()
		o.Set("branch", branch)
		o.Set("after", after)
		return o, err
	case "agyIndexed":
		r := tr()
		index := &AgyIndex{Count: num(get(get(c, "index"), "count"), 0), At: num(get(get(c, "index"), "at"), 0)}
		var prev *float64
		if p, ok := get(c, "prev").(float64); ok {
			prev = &p
		}
		moved, err := r.AgyIndexed(index, prev)
		if err != nil {
			return nil, err
		}
		branch, err := r.AgyBranch()
		if err != nil {
			return nil, err
		}
		page, err := r.ReadBefore(-1, 400)
		o := jsonx.NewObject()
		o.Set("moved", moved)
		o.Set("branch", branch)
		o.Set("page", pageJS(page))
		return o, err
	case "agyUserText":
		raw, _ := get(c, "raw").(string)
		return AgyUserText(raw), nil
	case "agyTool":
		var out any
		err := func() (err error) {
			defer guard(&err)
			name, _ := get(c, "tool").(string)
			n, input := AgyTool(name, getU(c, "args"))
			out = obj("name", n, "input", input)
			return nil
		}()
		return out, err
	case "agyAnswers":
		result, _ := get(c, "result").(string)
		return AgyAnswers(result, get(c, "input")), nil
	case "images":
		entries, err := os.ReadDir(images.Dir)
		if err != nil {
			return nil, err
		}
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		sort.Strings(names)
		out := []any{}
		for _, n := range names {
			b, err := os.ReadFile(filepath.Join(images.Dir, n))
			if err != nil {
				return nil, err
			}
			sum := sha256.Sum256(b)
			out = append(out, n+" "+hex.EncodeToString(sum[:]))
		}
		return out, nil
	default:
		return nil, errors.New("unknown op " + op)
	}
}
