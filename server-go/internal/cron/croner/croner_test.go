package croner

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// golden.json is produced by testdata/gen.mjs running the real croner 10.0.1
// under Node (see that file).
type goldenFile struct {
	Croner string       `json:"croner"`
	Cases  []goldenCase `json:"cases"`
	Calib  []struct {
		P     string `json:"p"`
		Round int    `json:"round"`
		Year  *int   `json:"year"`
	} `json:"calib"`
}

type goldenCase struct {
	P    string `json:"p"`
	TZ   string `json:"tz"`
	Sys  string `json:"sys"`
	Err  string `json:"err"`
	From []struct {
		At   string    `json:"at"`
		Next []*string `json:"next"`
	} `json:"from"`
}

func loadGolden(t *testing.T) goldenFile {
	t.Helper()
	b, err := os.ReadFile("testdata/golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var g goldenFile
	if err := json.Unmarshal(b, &g); err != nil {
		t.Fatal(err)
	}
	return g
}

// goldenNow is a fixed "now" for the constructor's schedule() search; the
// golden data was recorded in 2026.
var goldenNow = time.Date(2026, 11, 9, 0, 0, 0, 0, time.UTC)

func TestGolden(t *testing.T) {
	g := loadGolden(t)
	if len(g.Cases) == 0 {
		t.Fatal("no golden cases")
	}
	var runs, errs, fails int
	for _, gc := range g.Cases {
		sys, err := time.LoadLocation(gc.Sys)
		if err != nil {
			t.Fatalf("load %q: %v", gc.Sys, err)
		}
		name := fmt.Sprintf("%q tz=%q sys=%s", gc.P, gc.TZ, gc.Sys)
		c, err := parseAt(gc.P, gc.TZ, sys, goldenNow)
		if gc.Err != "" {
			errs++
			if err == nil {
				fails++
				t.Errorf("%s: accepted, croner throws %q", name, gc.Err)
			} else if err.Error() != gc.Err {
				fails++
				t.Errorf("%s: error\n got  %q\n want %q", name, err.Error(), gc.Err)
			}
			continue
		}
		if err != nil {
			fails++
			t.Errorf("%s: rejected (%v), croner accepts", name, err)
			continue
		}
		for _, f := range gc.From {
			at, err := time.Parse(time.RFC3339Nano, f.At)
			if err != nil {
				t.Fatal(err)
			}
			ms := at.UnixMilli()
			for i, want := range f.Next {
				runs++
				got, ok, nerr := c.next(ms)
				var gotS string
				switch {
				case nerr != nil:
					gotS = "throw:" + nerr.Error()
				case !ok:
					gotS = "null"
				default:
					gotS = time.UnixMilli(got).UTC().Format("2006-01-02T15:04:05.000Z")
				}
				wantS := "null"
				if want != nil {
					wantS = *want
				}
				if gotS != wantS {
					fails++
					t.Errorf("%s from %s run %d: got %s want %s", name, f.At, i+1, gotS, wantS)
					break
				}
				if !ok {
					break
				}
				ms = got
			}
		}
		if fails > 40 {
			t.Fatal("too many failures")
		}
	}
	t.Logf("golden: %d cases (%d rejections), %d next-run checks", len(g.Cases), errs, runs)
}

// TestStackCalibration checks maxRecurseDepth against the start years at
// which Node overflowed its stack in CronDate.recurse.
func TestStackCalibration(t *testing.T) {
	g := loadGolden(t)
	old := depthLimit
	depthLimit = 1 << 30
	defer func() { depthLimit = old }()
	for _, cb := range g.Calib {
		if cb.Year == nil {
			t.Logf("%q round %d: no overflow in Node", cb.P, cb.Round)
			continue
		}
		p, err := newPattern(cb.P)
		if err != nil {
			t.Fatal(err)
		}
		depth := func(y int) int {
			tz := tzCtx{loc: time.UTC, name: "UTC"}
			d := newCronDate(time.Date(y, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli(), tz)
			d.v[fSecond]++
			d.apply()
			_, _ = d.recurse(p, 0, 0)
			return d.maxDepth
		}
		over, under := depth(*cb.Year), depth(*cb.Year+1)
		t.Logf("%q round %d: Node overflows from %d (depth %d), not from %d (depth %d)", cb.P, cb.Round, *cb.Year, over, *cb.Year+1, under)
		if !(under < maxRecurseDepth && over >= maxRecurseDepth) {
			t.Errorf("%q: maxRecurseDepth %d not in (%d, %d]", cb.P, maxRecurseDepth, under, over)
		}
	}
}

func TestPublicAPI(t *testing.T) {
	c, err := Parse("0 9 * * 1", "Asia/Tokyo")
	if err != nil {
		t.Fatal(err)
	}
	got, ok := c.Next(time.Date(2026, 9, 12, 16, 4, 27, 0, time.UTC))
	if !ok || !got.Equal(time.Date(2026, 9, 14, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("Next = %v %v", got, ok)
	}
	if got.Location().String() != "Asia/Tokyo" {
		t.Fatalf("location %v", got.Location())
	}
	if _, err := Parse("0 9 * * 1", "Foo/Bar"); err == nil || !strings.Contains(err.Error(), "Invalid time zone specified: Foo/Bar") {
		t.Fatalf("bad tz err = %v", err)
	}
	if _, err := Parse("61 * * * *", ""); err == nil || err.Error() != "CronPattern: Invalid value for minute: 61" {
		t.Fatalf("bad pattern err = %v", err)
	}
	if c, err := Parse("@daily", ""); err != nil || c.Pattern() != "0 0 * * *" {
		t.Fatalf("@daily = %v %v", c, err)
	}
}
