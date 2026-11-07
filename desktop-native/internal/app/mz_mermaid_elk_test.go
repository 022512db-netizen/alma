package app

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// mzElkCases are flowcharts whose Electron (beautiful-mermaid + ELK)
// layouts are in e2-out/elk/ref.txt.
var mzElkCases = [][2]string{
	{"classic", "graph TD\n    A[Start] --> B{Is it?}\n    B -->|Yes| C[OK]\n    C --> D[Rethink]\n    D --> B\n    B -->|No| E[End]"},
	{"fan", "flowchart TD\n    A[Client] --> B[Gateway]\n    B --> C[Auth]\n    B --> D[Orders]\n    B --> E[Billing]\n    C --> F[(Database)]\n    D --> F\n    E --> F"},
	{"long", "flowchart LR\n    A[Parse] --> B[Plan] --> C[Build] --> D[Ship]\n    A --> D\n    B --> E[Review]"},
	{"tree", "flowchart TD\n    A[Root] --> B[Left]\n    A --> C[Right]\n    B --> D[One]\n    B --> E[Two]\n    B --> F[Three]\n    C --> G[Four]"},
	{"skip", "flowchart TD\n    A[Start] --> B[Load]\n    A --> C[Cache]\n    B --> D[Done]\n    C --> D\n    A --> D"},
	{"shapes", "flowchart TD\n    A((Begin)) --> B{Choose}\n    B --> C([Stadium])\n    B --> D[(Store)]\n    C --> E{{Hex}}\n    D --> E"},
}

func mzElkLayout(t *testing.T, code string) *merFlow {
	t.Helper()
	var got *merFlow
	mzElkTrace = func(f *merFlow) { got = f }
	defer func() { mzElkTrace = nil }()
	if _, ok := merParse(code, merPalette(paletteLight)); !ok || got == nil {
		t.Fatalf("did not lay out: %q", code)
	}
	return got
}

func mzElkNode(f *merFlow, id string) *merNode {
	for _, n := range f.list {
		if n.id == id {
			return n
		}
	}
	return nil
}

// TestMzElkPlacement pins the Brandes-Köpf placements ELK gives.
func TestMzElkPlacement(t *testing.T) {
	near := func(name string, a, b float32) {
		t.Helper()
		if d := a - b; d < -1 || d > 1 {
			t.Errorf("%s: %v != %v", name, a, b)
		}
	}
	// tree: a parent sits over its median child; the root between.
	f := mzElkLayout(t, mzElkCases[3][1])
	n := func(id string) *merNode { return mzElkNode(f, id) }
	near("tree B over E", n("B").x, n("E").x)
	near("tree C over G", n("C").x, n("G").x)
	near("tree A between", n("A").x, (n("B").x+n("C").x)/2)
	// fan: the chain A-B-D-F stays straight.
	f = mzElkLayout(t, mzElkCases[1][1])
	near("fan A over B", n("A").x, n("B").x)
	near("fan B over D", n("B").x, n("D").x)
	near("fan D over F", n("D").x, n("F").x)
	if n("C").x >= n("D").x || n("D").x >= n("E").x {
		t.Errorf("fan order: %v %v %v", n("C").x, n("D").x, n("E").x)
	}
	near("fan C-D spacing", n("D").x-n("D").w/2-(n("C").x+n("C").w/2), mzElkNodeNode)
	// diamonds are square (estimateNodeSize).
	f = mzElkLayout(t, mzElkCases[0][1])
	near("diamond square", n("B").w, n("B").h)
	// a back edge leaves its source's upper side and enters the target's
	// lower one, through the layers between.
	for _, e := range f.edges {
		if e.from.id == "D" && e.to.id == "B" {
			pts := mzElkPts(e)
			if e.mz == nil || !(pts[1] > pts[len(pts)-1]) {
				t.Errorf("back edge D>B not routed upward: %v", pts)
			}
		}
	}
	// skip: the long edge A>D is bundled with A's fan-out, as in Electron.
	f = mzElkLayout(t, mzElkCases[4][1])
	for _, e := range f.edges {
		if e.mz == nil {
			t.Errorf("%s>%s has no route", e.from.id, e.to.id)
		}
	}
	// Every layer keeps its spacing.
	for _, c := range mzElkCases {
		f := mzElkLayout(t, c[1])
		horiz := strings.Contains(c[1], " LR")
		by := map[int][]*merNode{}
		for _, n := range f.list {
			by[n.layer] = append(by[n.layer], n)
		}
		for _, ls := range by {
			for i := range ls {
				for j := range ls {
					a, b := ls[i], ls[j]
					if i == j {
						continue
					}
					ac, aw, bc, bw := a.x, a.w, b.x, b.w
					if horiz {
						ac, aw, bc, bw = a.y, a.h, b.y, b.h
					}
					if ac < bc && ac+aw/2+10 > bc-bw/2+0.5 {
						t.Errorf("%s: %s and %s overlap", c[0], a.id, b.id)
					}
				}
			}
		}
	}
}

// TestMzElkDump prints the layouts (MZ_ELK_DUMP=1) to compare with
// ref.txt.
func TestMzElkDump(t *testing.T) {
	if os.Getenv("MZ_ELK_DUMP") == "" {
		t.Skip("MZ_ELK_DUMP unset")
	}
	var b strings.Builder
	for _, c := range mzElkCases {
		f := mzElkLayout(t, c[1])
		fmt.Fprintf(&b, "== %s\n", c[0])
		for _, n := range f.list {
			fmt.Fprintf(&b, "  %s c=%.0f,%.0f %.0fx%.0f\n", strings.ReplaceAll(n.id, "\x00", "~"), n.x, n.y, n.w, n.h)
		}
		for _, e := range f.edges {
			pts := mzElkPts(e)
			var s []string
			for i := 0; i+1 < len(pts); i += 2 {
				s = append(s, fmt.Sprintf("%.0f,%.0f", pts[i], pts[i+1]))
			}
			fmt.Fprintf(&b, "  %s>%s %s\n", strings.ReplaceAll(e.from.id, "\x00", "~"), strings.ReplaceAll(e.to.id, "\x00", "~"), strings.Join(s, " "))
		}
	}
	t.Log("\n" + b.String())
}
