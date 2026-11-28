package recorder

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
)

// The decode/resize deviation (image.go): Go's jpeg decode and its scaler
// are not jpeg-js and Skia, so hash_hex, the histogram and diff_pct may
// differ from Node's in their low bits. What they feed must not: for every
// pair of committed frames (testdata/imagefix, UI-like scenes drawn by
// record.mts, no real capture) the isDuplicate answer, which is both the
// dedup/skip of a capture and the visual-change trigger's, is the one
// Node's pipeline recorded in decisions.json; the decoded sizes the rotator
// works from are Node's too.
//
// diffPct is within fixtureDiffTol of Node's (an absolute fraction: 0.01
// is 144 of the 14,400 compare pixels, or a Hellinger distance off by
// 0.01). The scaler is Skia's own bicubic, which over jpeg-js's decode
// gives Node's thumbnails to a mean 0.006 of a level; what is left is the
// decoders' rounding (image/jpeg against jpeg-js, a mean half a level),
// measured at most 0.0070 over these pairs. pixDiff is held to the same
// tolerance; the histogram distance has its own, fixtureHistTol.
const fixtureDiffTol = 0.01

// fixtureHistTol bounds |hDist(Go) - hDist(Node)|, the number the 0.05
// histogram threshold reads. The decoders' rounding moves a pixel's grey
// across a bin edge now and then; over a noisy frame (browser_video) or a
// compare frame against a full capture that adds up to a measured max of
// 0.0070 over these 46 pairs, 0.0046 next to the threshold (browser_video,
// Go the higher). The tolerance is 0.01, the same 1.4x margin as diffPct's.
// A pair whose hDist, Go's or Node's, sits within it of the threshold
// could flip between the two pipelines; the test logs it as NEAR
// THRESHOLD. Where Go's distance is the lower of the two there, Go errs
// toward "duplicate" (the direction that drops a frame); the test logs
// that as GO LOWER. The closest such call is editor.cmp -> editor_panel30.cmp,
// Go 0.0518 against Node 0.0530 (-0.0012), a gap that comes from the
// decode/resample differences above, not from the distance itself.
// TestImageFixtureHistMargin holds every pair to its side of the threshold.
const fixtureHistTol = 0.01

type fixtureFile struct {
	Thresholds struct {
		Hist  float64 `json:"histogramChangeThreshold"`
		Pixel float64 `json:"pixelDiffThreshold"`
		Tol   float64 `json:"pixelTolerance"`
	} `json:"thresholds"`
	Frames map[string]struct{ W, H int } `json:"frames"`
	Pairs  []struct {
		Prev    string  `json:"prev"`
		Cur     string  `json:"cur"`
		Branch  string  `json:"branch"`
		IsDup   bool    `json:"isDup"`
		DiffPct float64 `json:"diffPct"`
		HDist   float64 `json:"hDist"`
		PixDiff float64 `json:"pixDiff"`
	} `json:"pairs"`
}

type fixtureFrame struct {
	w, h  int
	thumb []byte
	hash  string
	hist  []float64
}

func loadImageFixture(t *testing.T) (fixtureFile, func(string) *fixtureFrame) {
	t.Helper()
	dir := filepath.Join("testdata", "imagefix")
	b, err := os.ReadFile(filepath.Join(dir, "decisions.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fx fixtureFile
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatal(err)
	}
	if len(fx.Pairs) < 10 {
		t.Fatalf("only %d pairs", len(fx.Pairs))
	}
	frames := map[string]*fixtureFrame{}
	frame := func(name string) *fixtureFrame {
		if f := frames[name]; f != nil {
			return f
		}
		data, err := os.ReadFile(filepath.Join(dir, name+".jpg"))
		if err != nil {
			t.Fatal(err)
		}
		img := decodeImage(data)
		if img.empty() {
			t.Fatalf("%s: not decoded", name)
		}
		th := resizeCmp(img)
		f := &fixtureFrame{w: img.w, h: img.h, thumb: th.pix, hash: fnv1aGrayscaleHash(th.pix), hist: computeGrayHistogram(th.pix)}
		frames[name] = f
		return f
	}
	return fx, frame
}

// The histogram guard: for every pair that reaches the histogram, Go's
// distance falls on the same side of the threshold as Node's, and where Go
// sits closer to the threshold than Node, its gap is under half of Node's
// distance to it (the margin keeps 2x headroom). A gap that moves away from
// the threshold (browser_video1 -> browser_video2, Go 0.0046 higher above
// it) cannot flip a decision and is held only to fixtureHistTol.
func TestImageFixtureHistMargin(t *testing.T) {
	fx, frame := loadImageFixture(t)
	th := fx.Thresholds.Hist
	closest, closestRatio := "", math.Inf(1)
	for _, p := range fx.Pairs {
		if p.Branch == "hash" {
			continue
		}
		prev, cur := frame(p.Prev), frame(p.Cur)
		h := hellingerDistance(cur.hist, prev.hist)
		name := p.Prev + " -> " + p.Cur
		gap, margin := math.Abs(h-p.HDist), math.Abs(p.HDist-th)
		if (h < th) != (p.HDist < th) {
			t.Errorf("%s: Go %.4f and Node %.4f fall on different sides of the %.2f threshold", name, h, p.HDist, th)
			continue
		}
		if math.Abs(h-th) >= margin || gap == 0 {
			continue // Go no closer to the threshold than Node
		}
		if 2*gap >= margin {
			t.Errorf("%s: Go %.4f is %.4f closer to the %.2f threshold than Node %.4f, within 2x of Node's margin %.4f", name, h, gap, th, p.HDist, margin)
		}
		if r := margin / gap; r < closestRatio {
			closest, closestRatio = fmt.Sprintf("%s (Go %.4f Node %.4f, margin %.4f)", name, h, p.HDist, margin), r
		}
	}
	t.Logf("closest call toward the threshold: %s, margin/gap %.1fx", closest, closestRatio)
}

func TestImageFixtureDecisionsMatchNode(t *testing.T) {
	fx, frame := loadImageFixture(t)
	for name, want := range fx.Frames {
		if f := frame(name); f.w != want.W || f.h != want.H {
			t.Errorf("%s: decoded %dx%d, Node %dx%d", name, f.w, f.h, want.W, want.H)
		}
	}
	branches := map[string]int{}
	dups := 0
	var maxHistGap, maxHistGapAbs float64
	maxHistPair, higher, lower, equal, atThreshold := "", 0, 0, 0, 0
	for _, p := range fx.Pairs {
		prev, cur := frame(p.Prev), frame(p.Cur)
		got := isDuplicate(prev.thumb, prev.hist, prev.hash, cur.hash, cur.hist, cur.thumb, fx.Thresholds.Hist, fx.Thresholds.Pixel, fx.Thresholds.Tol)
		h := hellingerDistance(cur.hist, prev.hist)
		px := pixelDiffFraction(cur.thumb, prev.thumb, fx.Thresholds.Tol)
		branch := "histogram"
		switch {
		case prev.hash == cur.hash:
			branch = "hash"
		case h < fx.Thresholds.Hist:
			branch = "pixel"
		}
		name := p.Prev + " -> " + p.Cur
		if got == nil {
			t.Fatalf("%s: no answer", name)
		}
		// Go's own hash only matches for the same frame (Node's likewise);
		// a hash hit is a duplicate either way, so it counts as the pixel
		// layer's duplicate when Node got there through it.
		sameBranch := branch == p.Branch || (branch == "hash" && p.Branch == "pixel" && p.IsDup) || (p.Branch == "hash" && branch == "pixel" && got.isDup)
		if got.isDup != p.IsDup || !sameBranch {
			t.Errorf("%s: Go %s dup=%v, Node %s dup=%v (h %.4f/%.4f px %.4f/%.4f)", name, branch, got.isDup, p.Branch, p.IsDup, h, p.HDist, px, p.PixDiff)
			continue
		}
		if branch == p.Branch && math.Abs(got.diffPct-p.DiffPct) > fixtureDiffTol {
			t.Errorf("%s: diffPct %.4f, Node %.4f (tolerance %.3f)", name, got.diffPct, p.DiffPct, fixtureDiffTol)
		}
		if p.Branch != "hash" {
			gap := h - p.HDist
			if math.Abs(gap) > fixtureHistTol {
				t.Errorf("%s: h %.4f, Node %.4f (histogram tolerance %.4f)", name, h, p.HDist, fixtureHistTol)
			}
			if math.Abs(px-p.PixDiff) > fixtureDiffTol {
				t.Errorf("%s: px %.4f, Node %.4f (tolerance %.3f)", name, px, p.PixDiff, fixtureDiffTol)
			}
			switch {
			case gap > 0:
				higher++
			case gap < 0:
				lower++
			default:
				equal++
			}
			if math.Abs(gap) > maxHistGapAbs {
				maxHistGap, maxHistGapAbs, maxHistPair = gap, math.Abs(gap), name
			}
			t.Logf("HIST GAP %s: Go - Node %+.4f (Go %.4f Node %.4f)", name, gap, h, p.HDist)
			nearH := math.Abs(p.HDist-fx.Thresholds.Hist) <= fixtureHistTol || math.Abs(h-fx.Thresholds.Hist) <= fixtureHistTol
			nearPx := branch == "pixel" && (math.Abs(p.PixDiff-fx.Thresholds.Pixel) <= fixtureDiffTol || math.Abs(px-fx.Thresholds.Pixel) <= fixtureDiffTol)
			if nearH || nearPx {
				t.Logf("NEAR THRESHOLD %s: h %.4f (Node %.4f) px %.4f (Node %.4f)", name, h, p.HDist, px, p.PixDiff)
			}
			if nearH && gap < 0 {
				t.Logf("GO LOWER near the histogram threshold %s: Go %.4f, Node %.4f (%+.4f): errs toward duplicate", name, h, p.HDist, gap)
			}
			// A pair the histogram threshold alone decides: hDist in
			// 0.045-0.055 with the pixel diff under its threshold, so
			// below 0.05 it is a duplicate and above it a change.
			if math.Abs(p.HDist-fx.Thresholds.Hist) <= 0.005 && p.PixDiff < fx.Thresholds.Pixel {
				atThreshold++
			}
		}
		branches[p.Branch]++
		if p.IsDup {
			dups++
		}
		t.Logf("%s: %s dup=%v diff Go %.4f Node %.4f", name, p.Branch, p.IsDup, got.diffPct, p.DiffPct)
	}
	t.Logf("HIST GAP summary: Go higher %d, lower %d, equal %d; max |Go - Node| %.4f (%+.4f, %s), tolerance %.4f", higher, lower, equal, maxHistGapAbs, maxHistGap, maxHistPair, fixtureHistTol)
	if atThreshold == 0 {
		t.Fatalf("fixture lacks a pair at the histogram threshold (Node hDist 0.045-0.055, pixel diff under %.2f)", fx.Thresholds.Pixel)
	}
	// The fixture covers every layer and both answers.
	if branches["hash"] == 0 || branches["pixel"] == 0 || branches["histogram"] == 0 || dups == 0 || dups == len(fx.Pairs) {
		t.Fatalf("fixture lacks a case: branches %v, %d dups of %d", branches, dups, len(fx.Pairs))
	}
}
