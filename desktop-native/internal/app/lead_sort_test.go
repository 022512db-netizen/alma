package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

func TestLeadThreadSortOrders(t *testing.T) {
	kids := []api.LeadChild{
		{Ref: "alma:1", N: 1, State: "done", UpdatedAt: 1000},
		{Ref: "alma:2", N: 2, State: "working", UpdatedAt: 4000},
		{Ref: "alma:3", N: 3, State: "error", UpdatedAt: 5000},
		{Ref: "alma:4", N: 4, State: "needs_you", UpdatedAt: 2000},
		{Ref: "alma:5", N: 5, State: "starting", UpdatedAt: 3000},
		{Ref: "alma:6", N: 6, State: "done", UpdatedAt: 6000},
		{Ref: "alma:7", N: 7, State: "done", UpdatedAt: 7000, Archived: true},
		{Ref: "alma:8", N: 8, State: "working", UpdatedAt: 2500, Archived: true},
	}
	links := &api.LeadLinks{
		Lead:     &api.LeadInfo{Ref: "alma:lead", Active: true},
		Children: kids,
	}

	refs := func(list []api.LeadChild) []string {
		out := make([]string, len(list))
		for i, c := range list {
			out[i] = c.Ref
		}
		return out
	}
	assertRefs := func(name string, got, want []string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s: got %v, want %v", name, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%s: got %v, want %v", name, got, want)
			}
		}
	}

	// Running First: needs_you (4) -> working/starting newest first (5, 2) -> error (3) -> done newest first (6, 1).
	live, arch := leadKidsSorted(links, leadSortRunning)
	assertRefs("running live", refs(live), []string{"alma:4", "alma:5", "alma:2", "alma:3", "alma:6", "alma:1"})
	assertRefs("running archived", refs(arch), []string{"alma:8", "alma:7"})

	// Newest First: descending N.
	live, arch = leadKidsSorted(links, leadSortNewest)
	assertRefs("newest live", refs(live), []string{"alma:6", "alma:5", "alma:4", "alma:3", "alma:2", "alma:1"})
	assertRefs("newest archived", refs(arch), []string{"alma:8", "alma:7"})

	// Oldest First: ascending N.
	live, arch = leadKidsSorted(links, leadSortOldest)
	assertRefs("oldest live", refs(live), []string{"alma:1", "alma:2", "alma:3", "alma:4", "alma:5", "alma:6"})
	assertRefs("oldest archived", refs(arch), []string{"alma:7", "alma:8"})

	// Recently Active: descending UpdatedAt.
	live, arch = leadKidsSorted(links, leadSortRecent)
	assertRefs("recent live", refs(live), []string{"alma:6", "alma:3", "alma:2", "alma:5", "alma:4", "alma:1"})
	assertRefs("recent archived", refs(arch), []string{"alma:7", "alma:8"})

	// Unknown raw value defaults to running.
	if got := parseLeadSort("unknown"); got != leadSortRunning {
		t.Fatalf("parseLeadSort(unknown) = %q, want %q", got, leadSortRunning)
	}
	if got := parseLeadSort(""); got != leadSortRunning {
		t.Fatalf("parseLeadSort('') = %q, want %q", got, leadSortRunning)
	}
}

func TestLeadThreadSortPersistsPreference(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	h1 := &leadHub{}
	if got := h1.threadSort(); got != leadSortRunning {
		t.Fatalf("default threadSort = %q, want %q", got, leadSortRunning)
	}
	h1.setThreadSort(leadSortRecent)
	if got := h1.threadSort(); got != leadSortRecent {
		t.Fatalf("after setThreadSort = %q, want %q", got, leadSortRecent)
	}
	// Fresh hub reads the persisted preference back.
	h2 := &leadHub{}
	if got := h2.threadSort(); got != leadSortRecent {
		t.Fatalf("reloaded threadSort = %q, want %q", got, leadSortRecent)
	}
}

func TestLeadPanelSortMenuReordersCards(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	i18n.SetLanguage("en")
	a := New()
	defer a.Close()

	now := time.Now().UnixMilli()
	r := &leadRef{
		ref: "alma:lead-sort-ui",
		links: &api.LeadLinks{
			Ref:  "alma:lead-sort-ui",
			Lead: &api.LeadInfo{Ref: "alma:lead-sort-ui", Title: "Sort Lead", Goal: "Sort test", Active: true},
			Children: []api.LeadChild{
				{Ref: "herdr:p1", N: 1, Agent: "claude", Kind: "herdr", Title: "Thread Old Done", State: "done", UpdatedAt: now - 30_000},
				{Ref: "herdr:p2", N: 2, Agent: "codex", Kind: "herdr", Title: "Thread Mid Active", State: "working", UpdatedAt: now - 5_000},
				{Ref: "herdr:p3", N: 3, Agent: "pi", Kind: "herdr", Title: "Thread New Needs", State: "needs_you", UpdatedAt: now - 20_000},
			},
		},
	}
	p := canvasPalette(theme.Dark())

	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Background(p.Background).Children(func() {
			ui.Column(c).Width(leadPanelW).FillHeight().Children(func() {
				a.leadPanelBody(c, p, r)
			})
		})
	}, 420, 560)
	tt.SetScale(2)
	tt.SetDark(true)
	tt.SetFocused(true)
	tt.Frame()

	cardY := func(title string) float32 {
		t.Helper()
		ms := tt.FindAll(title)
		if len(ms) == 0 {
			t.Fatalf("missing %q", title)
		}
		return ms[0].Y
	}

	// Default is Running First: Needs (p3) < Working (p2) < Done (p1).
	if !(cardY("Thread New Needs") < cardY("Thread Mid Active") && cardY("Thread Mid Active") < cardY("Thread Old Done")) {
		t.Fatalf("running order wrong: needs=%.1f active=%.1f done=%.1f",
			cardY("Thread New Needs"), cardY("Thread Mid Active"), cardY("Thread Old Done"))
	}

	// Click the sort button to open the menu.
	if err := tt.Click("Sort"); err != nil {
		t.Fatalf("click Sort button: %v", err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()

	// Pick Oldest First from the dropdown.
	if err := tt.Click("Oldest First"); err != nil {
		t.Fatalf("click Oldest First: %v", err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()

	if got := a.leadHub().threadSort(); got != leadSortOldest {
		t.Fatalf("sort mode after click = %q, want %q", got, leadSortOldest)
	}
	// Oldest First: p1 < p2 < p3.
	if !(cardY("Thread Old Done") < cardY("Thread Mid Active") && cardY("Thread Mid Active") < cardY("Thread New Needs")) {
		t.Fatalf("oldest order wrong: p1=%.1f p2=%.1f p3=%.1f",
			cardY("Thread Old Done"), cardY("Thread Mid Active"), cardY("Thread New Needs"))
	}

	// Switch to Recently Active: p2 (now-5s) < p3 (now-20s) < p1 (now-30s).
	if err := tt.Click("Sort"); err != nil {
		t.Fatalf("click Sort button on second open: %v", err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("Recently Active"); err != nil {
		t.Fatalf("click Recently Active: %v", err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if !(cardY("Thread Mid Active") < cardY("Thread New Needs") && cardY("Thread New Needs") < cardY("Thread Old Done")) {
		t.Fatalf("recent order wrong: p2=%.1f p3=%.1f p1=%.1f",
			cardY("Thread Mid Active"), cardY("Thread New Needs"), cardY("Thread Old Done"))
	}
}
