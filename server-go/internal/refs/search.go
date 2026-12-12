package refs

// B84: GET /api/refs/search (api.ts → registry.ts searchReferences). Go
// answers when every requested kind's provider can be answered here
// (search_providers.go); a provider that needs Node's work (an FTS fallback,
// a file tree, a thread's transcript, a plan snapshot) defers the request.
// What only Node's process holds — the loaded skills, the MCP servers and
// their tools, whether the memory service is up, Intl's default time zone —
// comes from one op, nodebridge.RefsSearchRuntime (SearchRuntime).

import (
	"context"
	"database/sql"
	"math"
	"net/http"
	"sort"
	"strings"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// searchCtx is one search: the provider options and the ReferenceContext.
type searchCtx struct {
	s     *Service
	ctx   context.Context
	db    *sql.DB
	query string // trimmed
	limit int    // perKind
	fav   bool

	threadID, workspaceID *string // nil: null
	timeZone              *string // nil: undefined
	lang                  string  // pickerLang(?lang=)
	rt                    *jsonx.Object

	tr threadRead // G324: the thread's one read
}

// kindOrder is REFERENCE_KIND_META[kind].order.
var kindOrder = func() map[string]int {
	m := map[string]int{}
	for _, k := range kindMetas {
		m[k.kind] = k.order
	}
	return m
}()

// searchKinds maps a kind to its Go provider.
var searchKinds = map[string]func(*searchCtx) ([]candidate, error){
	"date":     (*searchCtx).date,
	"thread":   (*searchCtx).thread,
	"message":  (*searchCtx).messageKind,
	"artifact": (*searchCtx).artifactKind,
	"tool":     (*searchCtx).toolKind,
	"snippet":  (*searchCtx).snippet,
	"file":     (*searchCtx).file,
	"project":  (*searchCtx).project,
	"host":     (*searchCtx).host,
	"skill":    (*searchCtx).skill,
	"agent":    (*searchCtx).agent,
	"mission":  (*searchCtx).mission,
	"plan":     (*searchCtx).plan,
	"prompt":   (*searchCtx).prompt,
	"mcp":      (*searchCtx).mcp,
	"model":    (*searchCtx).model,
	"memory":   (*searchCtx).memory,
	"task":     (*searchCtx).task,
	"provider": (*searchCtx).provider,
	"cron":     (*searchCtx).cron,
	"module":   (*searchCtx).module,
	"mail":     (*searchCtx).mail,
	"rearview": (*searchCtx).rearview,
	"crystal":  (*searchCtx).crystal,
	"bundle":   (*searchCtx).bundle,
	"scratch":  (*searchCtx).scratch,
}

// positiveInt is `Number(str(v)) || undefined` where Go can stand in for
// it: absent/NaN/0 → none; a positive safe integer → n; else ok=false.
func positiveInt(v map[string][]string, k string) (n int, set, ok bool) {
	raw, has := qstr(v, k)
	if !has {
		return 0, false, true
	}
	f := jsonx.StringToNumber(raw)
	if math.IsNaN(f) || f == 0 {
		return 0, false, true
	}
	if f < 1 || f != math.Trunc(f) || f > 1<<20 {
		return 0, false, false
	}
	return int(f), true, true
}

// GET /api/refs/search
func (s *Service) search(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	v, ok := query(r)
	if !ok {
		return httpx.DeferBecause("search query")
	}
	q, has := qstr(v, "q")
	if !has {
		q, _ = qstr(v, "query")
	}
	var kinds []string
	rawKinds, has := qstr(v, "kinds")
	if !has {
		rawKinds, _ = qstr(v, "kind")
	}
	if rawKinds != "" {
		for _, k := range strings.Split(rawKinds, ",") {
			k = jsonx.TrimJS(k)
			if _, known := kindOrder[k]; known {
				kinds = append(kinds, k)
			}
		}
	}
	limit, limitSet, ok1 := positiveInt(v, "limit")
	perKind, perKindSet, ok2 := positiveInt(v, "limitPerKind")
	if !ok1 || !ok2 {
		return httpx.DeferBecause("search limit")
	}
	fav, _ := qstr(v, "favoritesOnly")
	c := &searchCtx{s: s, ctx: r.Context(), fav: fav == "true", query: jsonx.TrimJS(q)}
	if t, has := qstr(v, "threadId"); has {
		c.threadID = &t
	}
	if t, has := qstr(v, "workspaceId"); has {
		c.workspaceID = &t
	}
	if t, has := qstr(v, "timeZone"); has {
		c.timeZone = &t
	}
	if t, has := qstr(v, "lang"); has {
		c.lang = pickerLang(t)
	}

	requested := kinds
	if c.fav {
		requested = []string{"thread"}
	} else if len(kinds) == 0 {
		requested = Kinds
	}
	c.limit = 8
	if perKindSet {
		c.limit = perKind
	} else if len(kinds) == 1 {
		c.limit = 40
	}

	var want []string
	wanted := map[string]bool{}
	add := func(x string) {
		if !wanted[x] {
			wanted[x] = true
			want = append(want, x)
		}
	}
	for _, k := range requested {
		if searchKinds[k] == nil {
			return httpx.DeferBecause("search kind " + k)
		}
		switch k {
		case "skill":
			add("skills")
		case "mcp":
			add("mcp")
		case "memory":
			add("memory")
		case "date":
			if !c.fav && c.timeZone == nil {
				add("timeZone")
			}
		}
	}
	// G437: each hand-off to Node names its part (a kind is one of
	// kindOrder's fixed names).
	if c.db = s.db(); c.db == nil {
		return httpx.DeferBecause("no DB")
	}
	if len(want) > 0 {
		if s.SearchRuntime == nil {
			return httpx.DeferBecause("no search runtime")
		}
		rt, err := s.SearchRuntime(r.Context(), want)
		if err != nil || rt == nil {
			if why := httpx.DeferWhy(err); why != "" {
				return httpx.DeferBecause("search runtime: " + why)
			}
			return httpx.DeferBecause("search runtime")
		}
		c.rt = rt
	}

	flat := []candidate{}
	for _, k := range requested {
		hits, err := searchKinds[k](c)
		if err != nil {
			if why := httpx.DeferWhy(err); why != "" {
				return httpx.DeferBecause("search " + k + ": " + why)
			}
			return httpx.DeferBecause("search " + k)
		}
		flat = append(flat, head(hits, c.limit)...)
	}
	if c.query != "" {
		sort.SliceStable(flat, func(i, j int) bool {
			a, b := scoreOf(flat[i]), scoreOf(flat[j])
			if a != b {
				return a > b
			}
			return kindOrder[kindOf(flat[i])] < kindOrder[kindOf(flat[j])]
		})
	} else {
		sort.SliceStable(flat, func(i, j int) bool {
			a, b := kindOrder[kindOf(flat[i])], kindOrder[kindOf(flat[j])]
			if a != b {
				return a < b
			}
			return scoreOf(flat[i]) > scoreOf(flat[j])
		})
	}
	if limitSet {
		flat = head(flat, limit)
	}
	out := make([]any, len(flat))
	for i, h := range flat {
		out[i] = h
	}
	httpx.JSON(w, r, 200, obj("query", q, "results", out))
	return nil
}

func kindOf(c candidate) string { k, _ := c.Val("kind").(string); return k }
