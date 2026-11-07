//go:build e2e

package app

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestE2EFxPaRunner drives the runner's date popup's month-year chooser
// (open it, pick a month of the shown year, expand another year and pick
// one of its months) and drags the textarea's resizer.
func TestE2EFxPaRunner(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	cl, _, _ := qwPaSeed(t, base)
	app, err := cl.QwPaCreate(context.Background(), map[string]any{
		"name": "Diary", "icon": "📅", "promptTemplate": "Write about {{day}}: {{notes}}", "model": "fake:fake-1", "enabled": true,
		"placeholders": []map[string]any{
			{"id": "d1", "name": "day", "type": "date", "label": "Day", "required": true},
			{"id": "d2", "name": "notes", "type": "textarea", "label": "Notes", "required": false, "placeholder": "What happened"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	p := &pump{ch: make(chan func(), 4096)}
	main := New()
	main.post = p.post
	child := New()
	child.post = p.post
	r := &qwPaRunner{main: main, child: child, id: app.ID, app: app, pics: map[string]*qwPaPic{}}
	tt := ui.NewTester(r.view, qwPaRunW, qwPaRunH)
	tt.SetScale(2)
	child.Connect(base)
	defer child.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool { return child.connected })
	click := func(label string) {
		t.Helper()
		b, ok := tt.Find(label)
		if !ok {
			t.Fatalf("no %q", label)
		}
		tt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
	}
	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		adv := func(d time.Duration) { tt.Frame(); tt.Advance(d) }
		r.clear()
		r.inited = false
		adv(400 * time.Millisecond)
		*r.strs["d1"] = "2026-07-04"
		adv(300 * time.Millisecond)
		click("Show date picker")
		click("July 2026")
		adv(200 * time.Millisecond)
		shot(t, tt, scheme+"-fx-pa-month-menu")
		if tt.HasText("Today") {
			t.Errorf("%s: day grid still shown under the chooser", scheme)
		}
		click("Mar 2026")
		if _, ok := tt.Find("2026-03-15"); !ok {
			t.Fatalf("%s: March 2026 not shown after the pick", scheme)
		}
		click("March 2026")
		adv(200 * time.Millisecond) // the scroll to 2026 lands
		// The field's own year segment reads "2026" too: the row is the
		// last match.
		yearRow := func(y string) {
			t.Helper()
			rs := tt.FindAll(y)
			if len(rs) == 0 || rs[len(rs)-1].W == 0 {
				t.Fatalf("%s: no year row %s", scheme, y)
			}
			b := rs[len(rs)-1]
			tt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
			adv(300 * time.Millisecond)
			adv(100 * time.Millisecond)
		}
		yearRow("2026") // collapse it; 2027 then rises into view
		yearRow("2027")
		click("Jan 2027")
		if _, ok := tt.Find("2027-01-15"); !ok {
			t.Fatalf("%s: January 2027 not shown", scheme)
		}
		shot(t, tt, scheme+"-fx-pa-jan2027")
		tt.Key(0, ui.KeyEscape)
		adv(300 * time.Millisecond)

		// The textarea's resizer.
		g, ok := tt.Find("Resize")
		if !ok {
			t.Fatal("no resizer")
		}
		ta := fxPaTextareas[r.strs["d2"]]
		x, y := g.X+g.W/2, g.Y+g.H/2
		tt.Move(x, y)
		tt.Press(x, y)
		for i := 1; i <= 8; i++ {
			tt.Move(x, y+float32(i)*10)
			adv(16 * time.Millisecond)
		}
		tt.Release(x, y+80)
		adv(200 * time.Millisecond)
		if ta == nil || ta.h < 170 || ta.h > 190 {
			t.Errorf("%s: dragged height = %+v, want ≈180", scheme, ta)
		}
		shot(t, tt, scheme+"-fx-pa-textarea-resized")
		ta.h = 0
	}
}
