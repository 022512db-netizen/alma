package app

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Every sidebar card sits sidebarMargin in from the window's corner, so its
// radius is the window's less that margin (n1WindowCardRadius), whatever
// the system's window radius is: 26 on macOS 26, 16 on macOS 27. A fixed
// number (the herdr sidebar's 17.875, 26-sidebarMargin) is concentric on
// one release and not the next.
func TestN1SidebarCardsFollowTheWindowRadius(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	card := regexp.MustCompile(`Absolute\(\)\.Left\(sidebarMargin\)\.Top\(sidebarMargin\)\.Bottom\(sidebarMargin\)`)
	radius := regexp.MustCompile(`\.Radius\(([^)]*\)?)\)`)
	seen := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(string(b), "\n")
		for i, l := range lines {
			if !card.MatchString(l) {
				continue
			}
			seen++
			chain := strings.Join(lines[i:min(i+3, len(lines))], "\n")
			m := radius.FindStringSubmatch(chain)
			if m == nil || m[1] != "n1WindowCardRadius()" {
				t.Errorf("%s:%d: a sidebar card's radius is %v, not n1WindowCardRadius()", f, i+1, m)
			}
		}
	}
	if seen < 4 {
		t.Fatalf("found %d sidebar cards, want the four (Alma, project, GTD, herdr)", seen)
	}
}

func TestN1CardRadiusIsConcentricOnEachMacOS(t *testing.T) {
	if n1MacMajor() > 0 && n1MacMajor() < 26 {
		t.Skip("before macOS 26 the radius is fixed at 10")
	}
	old := n1SystemRadius
	defer func() { n1SystemRadius = old }()
	for _, r := range []int{26, 16} {
		n1SystemRadius = r
		if got, want := n1WindowCardRadius(), float32(r)-sidebarMargin; got != max(want, 6) {
			t.Errorf("window %d: card radius %v, want %v", r, got, want)
		}
	}
}

// A composer's corners follow the window's: radius less its gap to the
// window's nearest edge, never above its own design radius.
func TestN1ComposerRadiusIsConcentric(t *testing.T) {
	if n1MacMajor() > 0 && n1MacMajor() < 26 {
		t.Skip("before macOS 26 the radius is fixed at 10")
	}
	old := n1SystemRadius
	defer func() { n1SystemRadius = old }()
	type tcase struct {
		sys  int
		b    ui.Rect
		most float32
		want float32
	}
	cases := []tcase{
		{16, ui.Rect{}, 18.875, 6.25},                                  // not laid out yet: the chat composer's pb-3
		{26, ui.Rect{}, 18.875, 16.25},                                 //
		{16, ui.Rect{X: 300, Y: 600, W: 690.9, H: 90.25}, 18.875, 6.9}, // chat: pr 9.1, pb 9.75
		{16, ui.Rect{X: 300, Y: 600, W: 691.875, H: 72.4}, 14, 7.875},  // herdr: session line below, 8.125 to the right
		{26, ui.Rect{X: 300, Y: 600, W: 691.875, H: 72.4}, 14, 14},     // macOS 26: its own 14
		{16, ui.Rect{X: 300, Y: 500, W: 300, H: 100}, 18.875, 6},       // mid-window: no less than 6
	}
	got := make([]float32, len(cases))
	view := func(c *ui.Context) {
		for i, tc := range cases {
			n1SystemRadius = tc.sys
			got[i] = n1ConcentricRadius(c, tc.b, tc.most)
		}
		ui.Box(c).Fill()
	}
	tt := ui.NewTester(view, 1000, 700)
	tt.Frame()
	for i, tc := range cases {
		if d := got[i] - tc.want; d > 0.01 || d < -0.01 {
			t.Errorf("window %d, box %+v: radius %v, want %v", tc.sys, tc.b, got[i], tc.want)
		}
	}
}
