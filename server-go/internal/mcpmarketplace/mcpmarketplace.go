// Package mcpmarketplace is the Go port of GET /api/mcp-marketplace: the
// public MCP registry, fetched through networkFetch.
package mcpmarketplace

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
	"github.com/yetone/alma/server-go/internal/router"
)

// Group is the route group's kill-switch name.
const Group = "mcp-marketplace"

// RegistryURL is the registry Node reads.
var RegistryURL = "https://ravitemer.github.io/mcp-registry/registry.json"

// Register adds the route. resolve answers network.proxy type "system"
// (G363); nil leaves the fetch to Node under it.
func Register(r *router.Registry, db func() *sql.DB, resolve func(ctx context.Context, target string) (string, error)) {
	r.Handle(http.MethodGet, "/api/mcp-marketplace", Group, false, func(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
		fail := func(msg string) error {
			httpx.Error(w, r, 500, "Failed to fetch MCP marketplace: "+msg)
			return nil
		}
		res, err := providers.NetFetchVia(r.Context(), db, resolve, RegistryURL, []providers.Header{{Name: "User-Agent", Value: "Alma-Desktop-App"}})
		if errors.Is(err, providers.ErrUnportedFetch) {
			return httpx.ErrDefer
		}
		if err != nil {
			return fail(err.Error())
		}
		if !res.OK() {
			return fail("Failed to fetch MCP registry: " + strconv.Itoa(res.Status))
		}
		v, ok := res.JSON()
		if !ok {
			return httpx.ErrDefer // the SyntaxError's wording is V8's
		}
		reg, ok := jsonx.AsObject(v)
		if !ok {
			return httpx.ErrDefer
		}
		iso, ok, valid := isoDate(reg)
		if !ok {
			return httpx.ErrDefer
		}
		if !valid {
			return fail("Invalid time value")
		}
		out := jsonx.NewObject()
		if s, has := reg.Get("servers"); has {
			out.Set("servers", s)
		}
		out.Set("lastUpdated", iso)
		httpx.JSON(w, r, 200, out)
		return nil
	})
}

// isoDate is new Date(registry.generatedAt).toISOString(). ok=false for an
// input this port leaves to Node (a string to parse, an extended year);
// valid=false is the RangeError.
func isoDate(reg *jsonx.Object) (iso string, ok, valid bool) {
	g, has := reg.Get("generatedAt")
	var ms float64
	switch x := g.(type) {
	case nil:
		if !has {
			return "", true, false // new Date(undefined)
		}
		ms = 0 // new Date(null)
	case float64:
		ms = x
	case bool:
		if x {
			ms = 1
		}
	default:
		return "", false, false
	}
	if math.IsNaN(ms) || math.IsInf(ms, 0) || math.Abs(ms) > 8.64e15 {
		return "", true, false
	}
	ms = math.Trunc(ms)
	t := time.UnixMilli(int64(ms)).UTC()
	if t.Year() < 0 || t.Year() > 9999 {
		return "", false, false
	}
	return t.Format("2006-01-02T15:04:05.000Z"), true, true
}
