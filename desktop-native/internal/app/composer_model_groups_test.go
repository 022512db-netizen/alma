package app

import (
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// X: @Xezn_w — 希望增加模型供应商下级子菜单…magpie 添加过多供应商时不方便寻找.

func TestCmpVendor(t *testing.T) {
	for id, want := range map[string]string{
		"openai/gpt-5":                   "OpenAI",
		"anthropic/claude-sonnet-4.5":    "Anthropic",
		"google/gemini-2.5-pro":          "Google",
		"x-ai/grok-4":                    "xAI",
		"deepseek-ai/DeepSeek-V3":        "DeepSeek",
		"Qwen/Qwen3-235B-A22B":           "Qwen",
		"meta-llama/llama-4-maverick":    "Meta",
		"moonshotai/kimi-k2":             "Moonshot AI",
		"zai-org/GLM-4.6":                "Z.ai",
		"claude-opus-4-1":                "Anthropic",
		"gpt-5-mini":                     "OpenAI",
		"o3":                             "OpenAI",
		"gemini-2.5-flash":               "Google",
		"grok-code-fast-1":               "xAI",
		"glm-4.6":                        "Z.ai",
		"Pro/deepseek-ai/DeepSeek-R1":    "DeepSeek",
		"acme/acme-1":                    "acme",
		"my-finetune":                    "",
		"mistralai/mistral-large":        "Mistral",
		"bytedance-seed/seed-oss-36b":    "ByteDance",
		"some-router/claude-3-5-haiku":   "Anthropic",
		"unknown-vendor/unknown-model-x": "unknown-vendor",
	} {
		if _, got, _ := cmpVendor(id); got != want {
			t.Errorf("cmpVendor(%q) = %q, want %q", id, got, want)
		}
	}
}

func cmpTestModels(pid, pname string, ids ...string) []api.CmpModel {
	var out []api.CmpModel
	for _, id := range ids {
		out = append(out, api.CmpModel{ProviderID: pid, ProviderName: pname, ProviderType: "openai", ID: id, Name: id})
	}
	return out
}

func cmpPtrs(ms []api.CmpModel) []*api.CmpModel {
	out := make([]*api.CmpModel, len(ms))
	for i := range ms {
		out[i] = &ms[i]
	}
	return out
}

func TestCmpVendorGroups(t *testing.T) {
	router := cmpTestModels("mg", "Magpie",
		"openai/gpt-5", "anthropic/claude-sonnet-4.5", "openai/gpt-5-mini", "google/gemini-2.5-pro",
		"anthropic/claude-opus-4.1", "my-finetune", "x-ai/grok-4", "google/gemini-2.5-flash")
	gs := cmpVendorGroups(cmpPtrs(router))
	var got []string
	for _, g := range gs {
		got = append(got, fmt.Sprintf("%s:%d", g.name, len(g.models)))
	}
	// By name, Other ("" key) last; the models keep their order.
	if s := strings.Join(got, " "); s != "Anthropic:2 Google:2 OpenAI:2 xAI:1 :1" {
		t.Fatalf("groups %q", s)
	}
	if gs[2].models[0].ID != "openai/gpt-5" || gs[2].models[1].ID != "openai/gpt-5-mini" {
		t.Fatalf("OpenAI's order: %s, %s", gs[2].models[0].ID, gs[2].models[1].ID)
	}
	// One vendor's own models are not a router's.
	own := cmpTestModels("oa", "OpenAI", "gpt-5", "gpt-5-mini", "gpt-4.1", "o3", "o4-mini", "gpt-4o", "dall-e-3", "codex-mini")
	if gs := cmpVendorGroups(cmpPtrs(own)); gs != nil {
		t.Fatalf("a single vendor grouped: %v", gs)
	}
	// Few models stay as they are.
	if gs := cmpVendorGroups(cmpPtrs(router[:4])); gs != nil {
		t.Fatalf("four models grouped")
	}
}

// cmpRouterApp has a router with many models from several vendors, and two
// small providers: past cmpCascade.
func cmpRouterApp(t *testing.T) *App {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)
	a, _ := liveApp()
	a.client = api.NewClient(srv.URL)
	a.post = func(func()) {}
	var ids []string
	for i := range 12 {
		ids = append(ids, fmt.Sprintf("openai/gpt-5-v%d", i))
		ids = append(ids, fmt.Sprintf("anthropic/claude-v%d", i))
		ids = append(ids, fmt.Sprintf("google/gemini-v%d", i))
		ids = append(ids, fmt.Sprintf("deepseek/deepseek-v%d", i))
	}
	ids = append(ids, "house-model")
	ms := cmpTestModels("mg", "Magpie", ids...)
	ms = append(ms, cmpTestModels("lo", "Local", "llama3:8b", "llama3:70b")...)
	ms = append(ms, cmpTestModels("km", "Kimi Plan", "kimi-k2", "kimi-k2-turbo")...)
	a.cmp.models = ms
	a.favoriteModel = []string{"mg:anthropic/claude-v3"}
	return a
}

func TestModelPickerCascadeItems(t *testing.T) {
	a := cmpRouterApp(t)
	defer a.Close()
	items := a.cmpModelItems("km:kimi-k2")
	var rows []string
	for _, it := range items {
		switch {
		case it.m != nil:
			rows = append(rows, "m:"+it.m.ID)
		case it.group != "":
			r := "g:" + it.header
			if it.hasCur {
				r += "✓"
			}
			rows = append(rows, fmt.Sprintf("%s(%d)", r, len(it.gms)))
		default:
			rows = append(rows, "h:"+it.header)
		}
	}
	// Favorites as rows, then each provider one row (the selected one
	// first), then a router's vendors under its name.
	want := "h:Favorites m:anthropic/claude-v3 g:Kimi Plan✓(2) g:Local(2) h:Magpie g:Anthropic(12) g:DeepSeek(12) g:Google(12) g:OpenAI(12) g:Other(1)"
	if s := strings.Join(rows, " "); s != want {
		t.Fatalf("rows\n got %s\nwant %s", s, want)
	}
	// A search lists every match across them all.
	a.cmp.modelQ = "gemini v1"
	n := 0
	for _, it := range a.cmpModelItems("km:kimi-k2") {
		if it.group != "" {
			t.Fatalf("a search shows a group row %q", it.header)
		}
		if it.m != nil {
			n++
		}
	}
	if n < 3 { // gemini-v1, v10, v11
		t.Fatalf("search found %d models", n)
	}
	a.cmp.modelQ = ""
	// The router's name folds its vendors away.
	a.cmpToggleProvider("mg")
	for _, it := range a.cmpModelItems("") {
		if strings.HasPrefix(it.group, "mg\x00") {
			t.Fatalf("folded Magpie still shows %q", it.header)
		}
	}
}

// Few models: one list, a router's models under their vendors' names.
func TestModelPickerVendorHeaders(t *testing.T) {
	a := New()
	defer a.Close()
	a.cmp.models = cmpTestModels("mg", "Magpie",
		"openai/gpt-5", "anthropic/claude-sonnet-4.5", "openai/gpt-5-mini", "google/gemini-2.5-pro",
		"anthropic/claude-opus-4.1", "x-ai/grok-4", "google/gemini-2.5-flash", "openai/o3")
	var rows []string
	for _, it := range a.cmpModelItems("") {
		switch {
		case it.m != nil:
			rows = append(rows, it.m.ID)
		case it.vsub:
			rows = append(rows, "~"+it.header)
		default:
			rows = append(rows, "#"+it.header)
		}
	}
	want := "#Magpie ~Anthropic anthropic/claude-sonnet-4.5 anthropic/claude-opus-4.1 ~Google google/gemini-2.5-pro google/gemini-2.5-flash ~OpenAI openai/gpt-5 openai/gpt-5-mini openai/o3 ~xAI x-ai/grok-4"
	if s := strings.Join(rows, " "); s != want {
		t.Fatalf("rows\n got %s\nwant %s", s, want)
	}
	// ⌘⇧↓ steps vendor by vendor.
	items := a.cmpModelItems("")
	var sel []int
	for i, it := range items {
		if !it.cmpIsHeader() {
			sel = append(sel, i)
		}
	}
	if got := items[sel[cmpModelSectionStep(items, sel, 0, 1)]].m.ID; got != "google/gemini-2.5-pro" {
		t.Fatalf("⌘⇧↓ from Anthropic went to %q", got)
	}
}

// The picker opens a group's models beside it on hover, and by key with
// → (← back); a model picked there is the thread's.
func TestModelPickerCascadeUI(t *testing.T) {
	a := cmpRouterApp(t)
	defer a.Close()
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	frames := func(n int) {
		for range n {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	shot := func(name string) {
		dir := os.Getenv("ALMA_PICKER_SHOTS")
		if dir == "" {
			return
		}
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		_ = png.Encode(f, tt.Image())
	}
	frames(20)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	frames(30)
	if !a.cmp.modelOpen {
		t.Fatal("⌘⇧M did not open the model menu")
	}
	for _, s := range []string{"Favorites", "Magpie", "Google", "OpenAI", "Kimi Plan", "Local"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q in the picker: %q", s, tt.Texts())
		}
	}
	if tt.HasText("google/gemini-v5") {
		t.Fatal("a group's models show before it is opened")
	}
	shot("picker-cascade")

	g, ok := tt.Find("Google")
	if !ok {
		t.Fatal("no Google row")
	}
	tt.Move(g.X+g.W/2, g.Y+g.H/2)
	frames(30)
	if a.cmp.modelSub != "mg\x00google" {
		t.Fatalf("hovering Google opened %q", a.cmp.modelSub)
	}
	r, ok := tt.Find("google/gemini-v5")
	if !ok {
		t.Fatalf("Google's models did not open: %q", tt.Texts())
	}
	if r.X < g.X+g.W {
		t.Fatalf("the models opened at x %v, not beside the row (ends %v)", r.X, g.X+g.W)
	}
	shot("picker-cascade-google")

	// Click one: it is the thread's model and the menu closes.
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	frames(30)
	if a.cmp.modelOpen {
		t.Fatal("picking a model left the menu open")
	}
	if m := a.states["t1"].data.Model; m != "mg:google/gemini-v5" {
		t.Fatalf("thread model %q", m)
	}
	if a.cmp.modelSub != "" {
		t.Fatalf("the group %q stayed open", a.cmp.modelSub)
	}

	// By key: ↓ to a group, → opens it, ↓ moves in it, ← back, ↵ picks.
	tt.Move(5, 5)
	frames(10)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	frames(30)
	// The selected provider leads: Magpie's Anthropic, Deepseek, Google…
	steps := 0
	for ; steps < 12; steps++ {
		items := a.cmp.modelRows
		var sel []int
		for i, it := range items {
			if !it.cmpIsHeader() {
				sel = append(sel, i)
			}
		}
		if it := items[sel[a.cmp.modelHi]]; it.group == "mg\x00openai" {
			break
		}
		tt.Key(0, ui.KeyDown)
		frames(3)
	}
	tt.Key(0, ui.KeyRight)
	frames(20)
	if a.cmp.modelSub != "mg\x00openai" || !a.cmp.modelInSub {
		t.Fatalf("→ opened %q (keys in it %v)", a.cmp.modelSub, a.cmp.modelInSub)
	}
	if !tt.HasText("openai/gpt-5-v0") {
		t.Fatalf("OpenAI's models did not open: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyLeft)
	frames(10)
	if a.cmp.modelSub != "" {
		t.Fatalf("← left %q open", a.cmp.modelSub)
	}
	tt.Key(0, ui.KeyRight)
	frames(10)
	tt.Key(0, ui.KeyDown)
	frames(5)
	tt.Key(0, ui.KeyDown)
	frames(5)
	shot("picker-cascade-keys")
	tt.Key(0, ui.KeyEnter)
	frames(20)
	if m := a.states["t1"].data.Model; m != "mg:openai/gpt-5-v2" {
		t.Fatalf("↵ in the group picked %q", m)
	}
}

// The pointer slid over the group rows, up and down, in and out of their
// models, with ← / → between: the picker keeps one menu of models open and
// never panics (X: @Xezn_w — 鼠标在模型的折叠一级菜单滑动…一定时间后会触发整个
// Alma 闪退). A group opened below the open one used to build a second
// menu of models in the same frame, both on modelSubList: mygo's "a
// ListState shown by two Lists" panic, which took the whole app down.
func TestModelPickerCascadeHoverSlide(t *testing.T) {
	a := cmpRouterApp(t)
	defer a.Close()
	// More providers, so the list scrolls and its rows are recycled.
	for i := range 6 {
		a.cmp.models = append(a.cmp.models, cmpTestModels(fmt.Sprintf("p%d", i), fmt.Sprintf("Provider %d", i), fmt.Sprintf("m%d-a", i), fmt.Sprintf("m%d-b", i))...)
	}
	tt := ui.NewTester(a.View, 1280, 820)
	frame := func() {
		tt.Advance(8 * time.Millisecond)
		tt.Frame()
	}
	frames := func(n int) {
		for range n {
			frame()
		}
	}
	frames(20)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	frames(30)
	if !a.cmp.modelOpen {
		t.Fatal("⌘⇧M did not open the model menu")
	}
	rowAt := func(name string) ui.Rect {
		r, ok := tt.Find(name)
		if !ok {
			t.Fatalf("no %q row: %q", name, tt.Texts())
		}
		return r
	}
	top := rowAt("Local")
	x := top.X + top.W/2
	// From the first group row down the list's 300 points.
	y0, y1 := top.Y+top.H/2, top.Y+250
	opened := map[string]bool{}
	slide := func(from, to float32, step float32, dwell int) {
		if to < from {
			step = -step
		}
		for y := from; (step > 0 && y <= to) || (step < 0 && y >= to); y += step {
			tt.Move(x, y)
			frames(dwell)
			if a.cmp.modelSub != "" {
				opened[a.cmp.modelSub] = true
			}
			if !a.cmp.modelOpen {
				t.Fatal("the picker closed while the pointer slid over it")
			}
		}
	}
	for round := range 12 {
		step := float32(3 + round%4*5)
		dwell := 1 + round%3*4 // slow enough, at times, for the grace to run out
		slide(y0, y1, step, dwell)
		slide(y1, y0, step, dwell)
		// Into the open group's models and back.
		if a.cmp.modelSub != "" {
			if b := a.cmp.modelCoyote.subRect; b.W > 0 {
				tt.Move(b.X+b.W/2, b.Y+20)
				frames(10)
				tt.Move(b.X+b.W/2, b.Y+b.H-20)
				frames(10)
			}
		}
		tt.Wheel(x, (y0+y1)/2, 0, float32(40-round%2*80))
		frames(4)
		for _, k := range []ui.Key{ui.KeyDown, ui.KeyRight, ui.KeyDown, ui.KeyLeft, ui.KeyUp, ui.KeyRight, ui.KeyLeft} {
			tt.Key(0, k)
			frames(2)
		}
	}
	if len(opened) < 4 {
		t.Fatalf("sliding opened only %d groups: %v", len(opened), opened)
	}
}

// Top-level provider rows and router headers share one left axis, and a
// submenu of models with descriptions is tall enough not to clip the last
// model (Discord: Shovelry).
func TestModelPickerAlignmentAndSubmenuHeight(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)
	a, _ := liveApp()
	defer a.Close()
	a.client = api.NewClient(srv.URL)
	a.post = func(func()) {}
	a.cmp.models = []api.CmpModel{
		{ProviderID: "cc", ProviderName: "Claude Code (ACP)", ProviderType: "acp", ID: "opus", Name: "Opus 5.5", Description: "For complex work and everyday tasks"},
		{ProviderID: "cc", ProviderName: "Claude Code (ACP)", ProviderType: "acp", ID: "sonnet", Name: "Sonnet 5.5", Description: "Everyday coding tasks"},
		{ProviderID: "cx", ProviderName: "Codex CLI (ACP)", ProviderType: "acp", ID: "codex-1", Name: "Codex 1"},
		{ProviderID: "gg", ProviderName: "Google Gemini", ProviderType: "google", ID: "gemini-2.5", Name: "Gemini 2.5"},
		{ProviderID: "agy", ProviderName: "agy", ProviderType: "acp", ID: "openai/gpt-5", Name: "GPT-5"},
		{ProviderID: "agy", ProviderName: "agy", ProviderType: "acp", ID: "anthropic/claude-5", Name: "Claude 5"},
		{ProviderID: "agy", ProviderName: "agy", ProviderType: "acp", ID: "google/gemini-4", Name: "Gemini 4 Neon"},
		{ProviderID: "agy", ProviderName: "agy", ProviderType: "acp", ID: "deepseek/r1", Name: "DeepSeek R1"},
		{ProviderID: "agy", ProviderName: "agy", ProviderType: "acp", ID: "x-ai/grok-4", Name: "Grok 4"},
		{ProviderID: "agy", ProviderName: "agy", ProviderType: "acp", ID: "qwen/qwen3", Name: "Qwen 3"},
	}
	a.collapsedProv = []string{"agy"}
	a.states["t1"].data.Model = "agy:google/gemini-4"

	tt := ui.NewTester(a.View, 1280, 820)
	frames := func(n int) {
		for range n {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	frames(20)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	frames(30)
	if !a.cmp.modelOpen {
		t.Fatal("⌘⇧M did not open the model menu")
	}

	cc, ok := tt.Find("Claude Code (ACP)")
	if !ok {
		t.Fatalf("missing Claude Code (ACP): %q", tt.Texts())
	}
	agy, ok := tt.Find("agy")
	if !ok {
		t.Fatalf("missing agy: %q", tt.Texts())
	}
	if diff := cc.X - agy.X; diff < -1 || diff > 1 {
		t.Fatalf("provider label X misaligned: Claude Code (ACP) at %.2f vs agy at %.2f (diff %.2f)", cc.X, agy.X, diff)
	}

	// Open Claude Code (ACP) submenu: both models with descriptions must fit unclipped.
	tt.Move(cc.X+cc.W/2, cc.Y+cc.H/2)
	frames(30)
	if a.cmp.modelSub != "cc" {
		t.Fatalf("hovering Claude Code (ACP) opened %q", a.cmp.modelSub)
	}
	desc, ok := tt.Find("Everyday coding tasks")
	if !ok {
		t.Fatalf("Sonnet 5.5 description missing: %q", tt.Texts())
	}
	idRect, ok := tt.Find("sonnet")
	if !ok {
		t.Fatalf("Sonnet 5.5 id missing: %q", tt.Texts())
	}
	sub := a.cmp.modelCoyote.subRect
	if sub.H <= 0 {
		t.Fatalf("submenu bounds empty: %+v", sub)
	}
	if idRect.Y+idRect.H > sub.Y+sub.H+0.5 {
		t.Fatalf("Sonnet 5.5 clipped by submenu: id bottom %.2f (desc %.2f) > submenu bottom %.2f (sub %+v)",
			idRect.Y+idRect.H, desc.Y+desc.H, sub.Y+sub.H, sub)
	}
}
