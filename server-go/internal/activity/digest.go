package activity

import (
	"database/sql"
	"math"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// jsRound is Math.round.
func jsRound(x float64) float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return x
	}
	f := math.Floor(x)
	if x-f >= 0.5 {
		f++
	}
	return f
}

func num(f float64) string {
	if f == 0 {
		return "0" // -0 too, as String(-0)
	}
	return jsonx.FormatNumber(f)
}

// collapse is s.replace(/\s+/g, ' ').
func collapse(s string) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		if jsonx.IsJSSpace(r) {
			if !space {
				b.WriteByte(' ')
			}
			space = true
			continue
		}
		space = false
		b.WriteRune(r)
	}
	return b.String()
}

// slice200 is s.slice(0, 200) in UTF-16 units and the result's length;
// a pair cut in half becomes U+FFFD, as Buffer.from does on send.
func slice200(s string) (string, int) {
	u := utf16.Encode([]rune(s))
	if len(u) > 200 {
		u = u[:200]
	}
	return string(utf16.Decode(u)), len(u)
}

// session is the part of an ActivitySessionRow the digest reads, checked
// to be the types the JS operates on (anything else defers).
type session struct {
	obj         *jsonx.Object
	id          any // passed back to the store's queries
	startedAt   float64
	endedAt     *float64
	durationMs  *float64
	appNames    []string
	status      any
	title       any
	description *string
}

func optNum(v any) (*float64, bool) {
	switch x := v.(type) {
	case nil:
		return nil, true
	case float64:
		return &x, true
	}
	return nil, false
}

func toDigestSession(rw row) (session, error) {
	o, err := toSession(rw)
	if err != nil {
		return session{}, err
	}
	s := session{obj: o, status: o.Val("analysisStatus"), title: o.Val("analysisTitle")}
	if s.id, err = sessionID(rw); err != nil {
		return s, err
	}
	var ok bool
	if s.startedAt, ok = o.Val("startedAt").(float64); !ok {
		return s, errDefer
	}
	if s.endedAt, ok = optNum(o.Val("endedAt")); !ok {
		return s, errDefer
	}
	if s.durationMs, ok = optNum(o.Val("durationMs")); !ok {
		return s, errDefer
	}
	apps, ok := o.Val("appNames").([]any)
	if !ok {
		return s, errDefer
	}
	for _, a := range apps {
		str, ok := a.(string)
		if !ok {
			return s, errDefer
		}
		s.appNames = append(s.appNames, str)
	}
	switch d := o.Val("analysisDescription").(type) {
	case nil:
	case string:
		s.description = &d
	default:
		if jsonx.Truthy(d) {
			return s, errDefer // .replace of a non-string throws
		}
	}
	return s, nil
}

func sessionRows(rows []row, err error) ([]session, error) {
	if err != nil {
		return nil, err
	}
	out := make([]session, 0, len(rows))
	for _, rw := range rows {
		s, err := toDigestSession(rw)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

// appDurations is an insertion-ordered Map<string, number>.
type appDurations struct {
	keys []string
	m    map[string]float64
}

func (a *appDurations) add(k string, v float64) {
	if a.m == nil {
		a.m = map[string]float64{}
	}
	if _, ok := a.m[k]; !ok {
		a.keys = append(a.keys, k)
	}
	a.m[k] += v
}

type perAppCacheKey struct {
	db *sql.DB
	id string
}

type perAppCacheEntry struct {
	startedAt   float64
	endedAt     float64
	eventCount  float64
	updatedAt   float64
	appNamesKey string
	dur         *appDurations
}

const perAppCacheMax = 2048

var perAppCache = struct {
	mu sync.RWMutex
	m  map[perAppCacheKey]perAppCacheEntry
}{m: map[perAppCacheKey]perAppCacheEntry{}}

func invalidatePerAppCache(db *sql.DB, id string) {
	if db == nil || id == "" {
		return
	}
	perAppCache.mu.Lock()
	delete(perAppCache.m, perAppCacheKey{db: db, id: id})
	perAppCache.mu.Unlock()
}

// perApp is ActivityStore.perAppDurationsForSession(id).
func perApp(db *sql.DB, id any, now float64) (*appDurations, error) {
	key, ok := id.(string)
	if !ok {
		return nil, errDefer
	}
	rw, err := getSession(db, key)
	if err != nil || rw == nil {
		return &appDurations{}, err
	}
	s, err := toDigestSession(rw)
	if err != nil {
		return nil, err
	}
	return perAppSession(db, s, now)
}

// perAppSession computes per-app focus durations for an already-loaded session,
// memoizing immutable closed sessions (endedAt != nil) keyed by their row
// fingerprint so repeated /digest polls do not re-query every closed session.
func perAppSession(db *sql.DB, s session, now float64) (*appDurations, error) {
	key, ok := s.id.(string)
	if !ok {
		return nil, errDefer
	}
	var (
		cacheable bool
		cacheKey  perAppCacheKey
		evCount   float64
		updAt     float64
		appsKey   string
	)
	if s.endedAt != nil {
		ec, ok1 := s.obj.Val("eventCount").(float64)
		ua, ok2 := s.obj.Val("updatedAt").(float64)
		if ok1 && ok2 {
			cacheable = true
			cacheKey = perAppCacheKey{db: db, id: key}
			evCount, updAt = ec, ua
			appsKey = strings.Join(s.appNames, "\x00")
			perAppCache.mu.RLock()
			if c, ok := perAppCache.m[cacheKey]; ok &&
				c.startedAt == s.startedAt && c.endedAt == *s.endedAt &&
				c.eventCount == evCount && c.updatedAt == updAt && c.appNamesKey == appsKey {
				perAppCache.mu.RUnlock()
				return c.dur, nil
			}
			perAppCache.mu.RUnlock()
		}
	}
	out := &appDurations{}
	end := now
	if s.endedAt != nil {
		end = *s.endedAt
	}
	rows, err := queryRows(db, `SELECT timestamp, app_name FROM activity_events WHERE session_id = ? AND kind = 'app_focus' ORDER BY timestamp ASC`, key)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		if len(s.appNames) > 0 {
			per := math.Max(0, (end-s.startedAt)/float64(len(s.appNames)))
			for _, a := range s.appNames {
				out.add(a, per)
			}
		}
		if cacheable {
			storePerAppCache(cacheKey, perAppCacheEntry{s.startedAt, *s.endedAt, evCount, updAt, appsKey, out})
		}
		return out, nil
	}
	app := func(v any) (*string, error) {
		switch x := v.(type) {
		case nil:
			return nil, nil
		case string:
			return &x, nil
		}
		return nil, errDefer
	}
	prevTs := s.startedAt
	prevApp, err := app(rows[0].get("app_name"))
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		ts, ok := r.get("timestamp").(float64)
		if !ok {
			return nil, errDefer
		}
		name, err := app(r.get("app_name"))
		if err != nil {
			return nil, err
		}
		if prevApp != nil && *prevApp != "" {
			out.add(*prevApp, math.Max(0, ts-prevTs))
		}
		prevTs = ts
		if name != nil {
			prevApp = name
		}
	}
	if prevApp != nil && *prevApp != "" {
		out.add(*prevApp, math.Max(0, end-prevTs))
	}
	if cacheable {
		storePerAppCache(cacheKey, perAppCacheEntry{s.startedAt, *s.endedAt, evCount, updAt, appsKey, out})
	}
	return out, nil
}

func storePerAppCache(k perAppCacheKey, e perAppCacheEntry) {
	perAppCache.mu.Lock()
	if len(perAppCache.m) >= perAppCacheMax {
		clear(perAppCache.m)
	}
	perAppCache.m[k] = e
	perAppCache.mu.Unlock()
}

// isoHHMM is new Date(ms).toISOString().slice(11, 16).
func isoHHMM(ms float64) (string, error) {
	t := math.Trunc(ms)
	if math.IsNaN(t) || math.Abs(t) > 8.64e15 {
		return "", errDefer // toISOString throws: a 500 this port leaves to Node
	}
	tm := time.UnixMilli(int64(t)).UTC()
	if tm.Year() < 0 || tm.Year() > 9999 {
		return "", errDefer
	}
	return tm.Format("15:04"), nil
}

// localMidnight is new Date().setHours(0, 0, 0, 0).
func localMidnight(now time.Time) float64 {
	y, m, d := now.Date()
	return float64(time.Date(y, m, d, 0, 0, 0, 0, now.Location()).UnixMilli())
}

// renderRichDigest is activityContext.renderRichDigest at now.
func renderRichDigest(db *sql.DB, now time.Time, lookbackMs, maxAnalyzed float64) (string, error) {
	nowMs := float64(now.UnixMilli())
	open, err := sessionRows(queryRows(db, `SELECT * FROM activity_sessions WHERE ended_at IS NULL`))
	if err != nil {
		return "", err
	}
	since := nowMs - lookbackMs
	recentAll, err := sessionRows(listSessions(db, 200, 0, &since, nil, ""))
	if err != nil {
		return "", err
	}
	var recent []session
	for _, s := range recentAll {
		if s.status == "analyzed" && jsonx.Truthy(s.title) && float64(len(recent)) < maxAnalyzed {
			recent = append(recent, s)
		}
	}
	midnight := localMidnight(now)
	today, err := sessionRows(listSessions(db, 500, 0, &midnight, nil, ""))
	if err != nil {
		return "", err
	}
	total := 0.0
	apps := &appDurations{}
	for _, s := range today {
		var d float64
		switch {
		case s.durationMs != nil:
			d = *s.durationMs
		case s.endedAt != nil && *s.endedAt != 0:
			d = *s.endedAt - s.startedAt
		}
		total += math.Max(0, d)
		per, err := perAppSession(db, s, nowMs)
		if err != nil {
			return "", err
		}
		for _, k := range per.keys {
			apps.add(k, per.m[k])
		}
	}
	type appDur struct {
		app string
		ms  float64
	}
	top := make([]appDur, 0, len(apps.keys))
	for _, k := range apps.keys {
		top = append(top, appDur{k, jsRound(apps.m[k])})
	}
	sort.SliceStable(top, func(i, j int) bool { return top[i].ms > top[j].ms })
	if len(top) > 5 {
		top = top[:5]
	}

	lines := []string{"# Recent activity digest", ""}
	if len(open) > 0 {
		s := open[0]
		names := strings.Join(s.appNames, ", ")
		if names == "" {
			names = "?"
		}
		lines = append(lines, "**Active session** ("+jsonx.ToString(s.obj.Val("id"))+") — "+names+
			", started "+num(jsRound((nowMs-s.startedAt)/60000))+" min ago, "+
			jsonx.ToString(s.obj.Val("eventCount"))+" events / "+jsonx.ToString(s.obj.Val("snapshotCount"))+" snapshots.", "")
	}
	if total > 0 {
		parts := make([]string, 0, len(top))
		for _, a := range top {
			parts = append(parts, a.app+" ("+num(jsRound(a.ms/60000))+"m)")
		}
		lines = append(lines, "**Today**: "+num(jsRound(total/60000))+" min active across "+num(float64(len(today)))+
			" sessions. Top apps: "+strings.Join(parts, ", ")+".", "")
	}
	if len(recent) > 0 {
		lines = append(lines, "**Recent sessions (last "+num(jsRound(lookbackMs/60000))+" min):**")
		for _, s := range recent {
			when, err := isoHHMM(s.startedAt)
			if err != nil {
				return "", err
			}
			dur := 0.0
			if s.durationMs != nil {
				dur = *s.durationMs
			}
			lines = append(lines, "- `"+jsonx.ToString(s.obj.Val("id"))+"` — "+when+" ("+num(jsRound(dur/60000))+"m) **"+jsonx.ToString(s.title)+"**")
			if s.description != nil && *s.description != "" {
				lines = append(lines, "  - "+collapse(*s.description))
			}
			frames, err := listOCR(db, s.id, 4)
			if err != nil {
				return "", err
			}
			n := 0
			for _, f := range frames {
				text, ok := f.text.(string)
				if !ok {
					return "", errDefer
				}
				x, l := slice200(collapse(text))
				if x == "" || n == 3 {
					continue
				}
				n++
				if l >= 200 {
					x += "…"
				}
				lines = append(lines, "  - OCR: "+x)
			}
		}
	}
	if len(lines) <= 2 {
		return "_No recent activity recorded._", nil
	}
	return strings.Join(lines, "\n"), nil
}

// clock is the digest's Date.now(); tests replace it on their Service.
func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) digest(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	q, err := parseQuery(r)
	if err != nil {
		return err
	}
	st, err := s.state(r, false)
	if err != nil {
		return err
	}
	if !st.Store {
		httpx.Error(w, r, http.StatusServiceUnavailable, "not initialized")
		return nil
	}
	lookback, ok := q.intArg("lookbackMin", "120")
	if !ok {
		return errDefer
	}
	maxKey := "maxAnalyzed"
	if _, has := q.get(maxKey); !has {
		maxKey = "maxCrystals"
	}
	maxAnalyzed, ok := q.intArg(maxKey, "8")
	if !ok {
		return errDefer
	}
	db, err := s.db()
	if err != nil {
		return err
	}
	md, err := renderRichDigest(db, s.now(), clamp(lookback, 5, 1440)*60000, clamp(maxAnalyzed, 1, 50))
	if err != nil {
		return err
	}
	httpx.Send(w, r, http.StatusOK, "text/markdown; charset=utf-8", []byte(md))
	return nil
}
