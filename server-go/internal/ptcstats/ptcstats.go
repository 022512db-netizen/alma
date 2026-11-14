// Package ptcstats is the Go port of GET /api/ptc/stats (electron/server.ts
// over tools/ptcStats.ts): the tokens run_script kept out of the model's
// context, from the ptc-stats.json Node's run_script appends to.
//
// Node keeps the parsed file in memory and writes it back synchronously on
// every run, so the file is what Node holds. Go reads the file and builds
// the answer as get() does: `{available: true, ...{...emptyData(),
// ...parsed, daily: parsed.daily ?? {}}, daily: values sorted by date
// descending}`. Node's own fallbacks defer, because their updatedAt is the
// moment Node first loaded the store, which Go cannot know: a missing or
// unreadable file, one that is not a JSON object, and one without
// updatedAt. So does a daily table get() would sort differently or throw
// on (a value that is not an object with a string date, or two equal
// dates).
package ptcstats

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// surrogateEscape finds a \uD800-\uDFFF escape: JSON.parse keeps a lone
// one, which sorts as itself in JS and as U+FFFD here.
var surrogateEscape = regexp.MustCompile(`(?i)\\u[d][89a-f][0-9a-f]{2}`)

// Group is the route group's kill-switch name.
const Group = "ptc"

// Register adds the route.
func Register(r *router.Registry) {
	r.Handle(http.MethodGet, "/api/ptc/stats", Group, false, get)
}

// statsPath is ptcStats.ts STATS_PATH: the platform data dir from
// os.homedir(), not ALMA_DATA_DIR.
func statsPath() (string, bool) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", false
	}
	var dir string
	switch runtime.GOOS {
	case "darwin":
		dir = filepath.Join(home, "Library", "Application Support", "alma")
	case "windows":
		a := os.Getenv("APPDATA")
		if a == "" {
			a = filepath.Join(home, "AppData", "Roaming")
		}
		dir = filepath.Join(a, "alma")
	default:
		x := os.Getenv("XDG_DATA_HOME")
		if x == "" {
			x = filepath.Join(home, ".local", "share")
		}
		dir = filepath.Join(x, "alma")
	}
	return filepath.Join(dir, "ptc-stats.json"), true
}

func get(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	p, ok := statsPath()
	if !ok {
		return httpx.ErrDefer
	}
	b, err := os.ReadFile(p)
	if err != nil || !utf8.Valid(b) || surrogateEscape.Match(b) {
		return httpx.ErrDefer
	}
	v, err := jsonx.Parse(b)
	if err != nil {
		return httpx.ErrDefer
	}
	parsed, ok := v.(*jsonx.Object)
	if !ok || !parsed.Has("updatedAt") {
		return httpx.ErrDefer
	}
	daily, ok := sortedDaily(parsed.Val("daily"))
	if !ok {
		return httpx.ErrDefer
	}
	out := jsonx.NewObject()
	out.Set("available", true)
	for _, k := range []string{"totalRuns", "totalToolCalls", "totalResultTokens", "totalStdoutTokens", "totalSavedTokens"} {
		out.Set(k, 0.0)
	}
	out.Set("daily", nil)
	out.Set("updatedAt", nil)
	for _, k := range parsed.Keys() {
		out.Set(k, parsed.Val(k))
	}
	out.Set("daily", daily)
	httpx.JSON(w, r, http.StatusOK, out)
	return nil
}

// sortedDaily is Object.values(parsed.daily ?? {}).sort((a, b) => a.date <
// b.date ? 1 : -1); ok is false where that would differ from a plain
// descending sort or throw.
func sortedDaily(v any) ([]any, bool) {
	out := []any{}
	if v == nil {
		return out, true
	}
	o, ok := v.(*jsonx.Object)
	if !ok {
		return nil, false
	}
	type day struct {
		date []uint16
		v    any
	}
	var days []day
	seen := map[string]bool{}
	for _, k := range o.Keys() {
		d, ok := o.Val(k).(*jsonx.Object)
		if !ok {
			return nil, false
		}
		date, ok := d.Val("date").(string)
		if !ok || seen[date] {
			return nil, false
		}
		seen[date] = true
		days = append(days, day{utf16.Encode([]rune(date)), d})
	}
	sort.Slice(days, func(i, j int) bool { return less16(days[j].date, days[i].date) })
	for _, d := range days {
		out = append(out, d.v)
	}
	return out, true
}

// less16 compares as JS strings do, by UTF-16 code unit.
func less16(a, b []uint16) bool {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return len(a) < len(b)
}
