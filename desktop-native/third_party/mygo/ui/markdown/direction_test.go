package markdown

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestTextDir(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want ui.Direction
		ok   bool
	}{
		{"- one\n- two", ui.LeftToRight, true},
		{"- مرحبا بالعالم\n- عنصر ثان", ui.RightToLeft, true},
		// An English term first doesn't turn Arabic prose (dir="auto" would).
		{"- React هو مكتبة لبناء الواجهات", ui.RightToLeft, true},
		{"> שלום עולם, זה ציטוט", ui.RightToLeft, true},
		// Code and tags don't count.
		{"- `const value = foo()` قيمة", ui.RightToLeft, true},
		{"<details><summary>تفاصيل</summary>", ui.RightToLeft, true},
		{"- 1, 2, 3", ui.LeftToRight, false},
		// A tie goes to the first word.
		{"- مرحبا hello", ui.RightToLeft, true},
		{"- hello مرحبا", ui.LeftToRight, true},
	} {
		got, ok := textDir(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("textDir(%q) = %v, %v; want %v, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
	if d, ok := detailsDir(`<details dir="rtl">`); !ok || d != ui.RightToLeft {
		t.Errorf("detailsDir rtl = %v %v", d, ok)
	}
	if d, ok := detailsDir(`<details open dir='ltr'>`); !ok || d != ui.LeftToRight {
		t.Errorf("detailsDir ltr = %v %v", d, ok)
	}
}

// An Arabic list in a left-to-right window lays its items out from the
// right, bullets there, as T3Code's lists with dir="rtl" do; an English
// one beside it stays on the left.
func TestRTLListFromTheRight(t *testing.T) {
	const w = 600
	src := "- مرحبا بالعالم\n- عنصر ثان\n\nbetween\n\n- english item\n"
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(w).Children(func() { View(c, src, nil) })
	}, w, 400)
	tt.Frame()
	ar, ok := tt.Find("مرحبا بالعالم")
	if !ok {
		t.Fatal("arabic item not found")
	}
	en, ok := tt.Find("english item")
	if !ok {
		t.Fatal("english item not found")
	}
	// An item's box fills its row but the marker's gutter: on the right
	// for the Arabic one, on the left for the English one.
	if !(en.X > 1 && en.X+en.W >= w-1) {
		t.Errorf("english item at %+v, want its marker on the left", en)
	}
	if !(ar.X < 1 && ar.X+ar.W <= w-en.X+1 && ar.X+ar.W < w-1) {
		t.Errorf("arabic item at %+v (english %+v), want its marker on the right", ar, en)
	}
}

// A closed Arabic fold's chevron points left, along its line.
func TestRTLDetailsFromTheRight(t *testing.T) {
	const w = 600
	src := "<details>\n<summary>تفاصيل إضافية</summary>\n\nمحتوى\n\n</details>\n"
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(w).Children(func() { View(c, src, nil) })
	}, w, 400)
	tt.Frame()
	r, ok := tt.Find("تفاصيل إضافية")
	if !ok {
		t.Fatal("summary not found")
	}
	if r.X < w/2 {
		t.Errorf("summary at %+v, want it against the right", r)
	}
}
