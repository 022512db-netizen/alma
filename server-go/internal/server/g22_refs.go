package server

// G22: GET /api/refs/search's runtime parts (go-b84-bridge.ts
// /__alma_go/refs-search-runtime) while the lazy Node child is idle, so a
// reference search does not boot Node. A Node booted now would hold:
//   - skills: its startup loadSkills() (no workspace), the enabled ones;
//   - mcp: listMcpServers(): the mcp_servers rows (installedAt desc), then
//     the MCP state's servers with no row; behind Go the state is Go's
//     (its initialize hands it over), each server's tools from it;
//   - memory: true (memoryService.initialize sets its db before anything
//     can fail, so getMemoryCount does not throw);
//   - timeZone: Intl's default zone, from TZ or /etc/localtime.
// What this port cannot read the same (a zone ICU renames, Windows, a
// copied zone file, Go not owning MCP) goes to Node. Kill switch
// ALMA_NODE_GEN_LAZY_REFSSEARCH=1.

import (
	"context"
	"os"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func (s *Server) refsSearchRuntime(ctx context.Context, want []string) (*jsonx.Object, error) {
	if o, ok := s.refsRuntimeIdle(ctx, want); ok {
		return o, nil
	}
	return s.Bridge.RefsSearchRuntime(ctx, want)
}

func (s *Server) refsRuntimeIdle(ctx context.Context, want []string) (*jsonx.Object, bool) {
	if !s.idleFor("REFSSEARCH") {
		return nil, false
	}
	out := jsonx.NewObject()
	has := func(k string) bool {
		for _, w := range want {
			if w == k {
				return true
			}
		}
		return false
	}
	if has("skills") {
		if s.Skills == nil {
			return nil, false
		}
		l, ok := s.Skills.RefsSkills(ctx)
		if !ok {
			return nil, false
		}
		out.Set("skills", l)
	}
	if has("mcp") {
		l, ok := s.refsMCPIdle(ctx)
		if !ok {
			return nil, false
		}
		out.Set("mcp", l)
	}
	if has("memory") {
		out.Set("memory", true)
	}
	if has("timeZone") {
		tz, ok := s.hostTimeZone()
		if !ok {
			return nil, false
		}
		out.Set("timeZone", tz)
	}
	return out, true
}

func (s *Server) refsMCPIdle(ctx context.Context) ([]any, bool) {
	if s.MCP == nil {
		return nil, false
	}
	db := s.DB()
	if db == nil {
		return nil, false
	}
	// A booted Node's initialize waited for Go's.
	s.MCP.Initialize(context.WithoutCancel(ctx))
	snap := s.MCP.View()
	tools := map[string][]*jsonx.Object{}
	for _, sv := range snap.Servers {
		tools[sv.Name] = sv.Tools // the state's Map: a later entry replaces
	}
	rows, err := db.QueryContext(ctx, `SELECT id, name, status, enabled, description FROM mcp_servers ORDER BY installed_at DESC`)
	if err != nil {
		return nil, false
	}
	defer rows.Close()
	type srv struct {
		id, name, status string
		enabled          bool
		desc             any
	}
	var list []srv
	seen := map[string]bool{}
	byName := map[string]int{}
	for rows.Next() {
		var id, name, status string
		var enabled int64
		var desc *string
		if rows.Scan(&id, &name, &status, &enabled, &desc) != nil {
			return nil, false
		}
		var d any
		if desc != nil {
			d = *desc
		}
		// byName.set: a later row of the same name replaces the value in
		// the first one's slot.
		if i, dup := byName[name]; dup {
			list[i] = srv{id, name, status, enabled != 0, d}
			continue
		}
		byName[name] = len(list)
		list = append(list, srv{id, name, status, enabled != 0, d})
		seen[name] = true
	}
	if rows.Err() != nil {
		return nil, false
	}
	for _, sv := range snap.Servers {
		if seen[sv.Name] {
			continue
		}
		seen[sv.Name] = true
		st := "disconnected"
		if sv.Initialized {
			st = "connected"
		} else if sv.LastError != nil && *sv.LastError != "" {
			st = "error"
		}
		list = append(list, srv{sv.Name, sv.Name, st, true, nil})
	}
	out := make([]any, 0, len(list))
	for _, v := range list {
		o := jsonx.NewObject()
		o.Set("id", v.id)
		o.Set("name", v.name)
		o.Set("status", v.status)
		o.Set("enabled", v.enabled)
		o.Set("description", v.desc)
		tl := []any{}
		for _, t := range tools[v.name] {
			to := jsonx.NewObject()
			to.Set("name", t.Val("name"))
			to.Set("description", t.Val("description"))
			tl = append(tl, to)
		}
		o.Set("tools", tl)
		out = append(out, o)
	}
	return out, true
}

var ianaZone = regexp.MustCompile(`^(Africa|America|Antarctica|Asia|Atlantic|Australia|Europe|Indian|Pacific)/[A-Za-z_]+$`)

// icuRenamed are zones whose ICU canonical id (what V8's Intl may answer)
// and IANA name differ, both spellings: those go to Node.
var icuRenamed = map[string]bool{
	"Asia/Kolkata": true, "Asia/Calcutta": true, "Asia/Kathmandu": true, "Asia/Katmandu": true,
	"Asia/Ho_Chi_Minh": true, "Asia/Saigon": true, "Asia/Yangon": true, "Asia/Rangoon": true,
	"America/Nuuk": true, "America/Godthab": true, "Europe/Kyiv": true, "Europe/Kiev": true,
	"Atlantic/Faroe": true, "Atlantic/Faeroe": true, "Pacific/Kanton": true, "Pacific/Enderbury": true,
	"Pacific/Chuuk": true, "Pacific/Truk": true, "Pacific/Pohnpei": true, "Pacific/Ponape": true,
	"Africa/Asmara": true, "Africa/Asmera": true, "America/Coral_Harbour": true, "America/Atikokan": true,
	"Asia/Dhaka": true, "Asia/Dacca": true, "Asia/Thimphu": true, "Asia/Thimbu": true,
	"Asia/Ulaanbaatar": true, "Asia/Ulan_Bator": true, "Asia/Macau": true, "Asia/Macao": true,
	"Atlantic/Reykjavik": true, "Pacific/Pago_Pago": true, "America/Ciudad_Juarez": true,
}

// hostTimeZone is Intl.DateTimeFormat().resolvedOptions().timeZone for the
// child: its TZ when that names a zone, else the zone /etc/localtime links
// to, or on Windows ICU's windowsZones entry (G345). A zone ICU spells
// otherwise, an offset or a file goes to Node.
func (s *Server) hostTimeZone() (string, bool) {
	z := s.nodeGetenv("TZ")
	if z == "" && runtime.GOOS == "windows" {
		var ok bool
		if z, ok = windowsHostZone(); !ok {
			return "", false
		}
	} else if z == "" {
		l, err := os.Readlink("/etc/localtime")
		if err != nil {
			return "", false
		}
		var ok bool
		if _, z, ok = strings.Cut(l, "zoneinfo/"); !ok {
			return "", false
		}
	}
	if !ianaZone.MatchString(z) || icuRenamed[z] {
		return "", false
	}
	if _, err := time.LoadLocation(z); err != nil {
		return "", false
	}
	return z, true
}
