package plugins

import (
	"context"
	"database/sql"
	"os"
	"slices"
	"sort"
	"strings"

	"github.com/yetone/alma/server-go/internal/httpx"
)

// G1 (PLAN.md): the enabled-plugin set, read by Go from the plugins
// directory and the database the way pluginManager.loadPlugins builds its
// map and activateEnabledPlugins picks what to activate — without running
// any plugin code. It says what the enabled plugins may contribute:
//
//   - providers: an enabled plugin with providers:manage granted
//     (context.providers.register throws without it);
//   - tools: an enabled plugin with tools:register granted
//     (context.tools.register throws without it) that is not dormant;
//   - hooks: any enabled plugin (context.events.on is not gated) that is
//     not dormant (G46, live.go: Node saw its code register neither).
//
// "May" is an upper bound: a plugin that fails to activate or never calls
// register contributes nothing, and Node's own registry stays the answer
// for what is registered. What the set rules out, Node cannot have —
// except a registration that outlived a later permission revoke, which
// Node's plugin-set-node push (nodebridge) still reports.

// SetKill is G1's kill switch: ALMA_NODE_GEN_PLUGIN_SET=1, implied by
// ALMA_NODE_GEN_OWNER=1 and ALMA_NODE_GEN_REGISTRY=1. Go then asks Node
// for its plugin registry as before.
func SetKill() bool {
	return os.Getenv("ALMA_NODE_GEN_PLUGIN_SET") == "1" || os.Getenv("ALMA_NODE_GEN_OWNER") == "1" ||
		os.Getenv("ALMA_NODE_GEN_REGISTRY") == "1"
}

// Set is the enabled-plugin set and what it may contribute. Known=false:
// Go cannot tell (a directory or manifest it cannot read as Node would,
// or plugins on disk while the database is not open).
type Set struct {
	Known     bool
	Enabled   []string // enabled plugin ids, in scan order
	Providers bool
	Tools     bool
	Hooks     bool // an enabled plugin that is not dormant (G46)
	// Why is, when Known is false, why Go cannot tell: a fixed phrase for
	// the Node wake reason (G349).
	Why string
	// HooksWhy is, when Hooks, why: the kinds of live call (or of report
	// missing) that keep its plugins from being dormant, sorted, for the
	// boot wake reason (G350).
	HooksWhy string

	dormant []*LiveEntry // per Enabled: its report when dormant, else nil
	sigs    []string     // per Enabled: its permissions and settings
	disks   []*disk      // per Enabled: its directory and manifest (G361)
}

// NodeFree is a known set whose every enabled plugin is dormant (G46), or
// none: no plugin needs Node running until one of theirs is used.
func (s Set) NodeFree() bool { return s.Known && !s.Hooks }

// Dormant lists the enabled plugins that are dormant (G46).
func (s Set) Dormant() []string {
	var out []string
	for i, e := range s.dormant {
		if e != nil {
			out = append(out, s.Enabled[i])
		}
	}
	return out
}

// Empty is a known set with no enabled plugin.
func (s Set) Empty() bool { return s.Known && len(s.Enabled) == 0 }

// NoProviders is a known set in which no plugin may register a provider.
func (s Set) NoProviders() bool { return s.Known && !s.Providers }

// TouchesTurn is the plugins_touch_turn gate's answer (R7b5) for a turn on
// model ("providerId:modelId"): a plugin provider's model, a plugin tool
// the turn may offer, or a hook (chat.message.willSend and the rest) an
// enabled plugin may have registered. Unknown is true.
func (s Set) TouchesTurn(model string) bool {
	if !s.Known {
		return true
	}
	if s.Providers && strings.HasPrefix(model, "plugin:") {
		return true
	}
	return s.Tools || s.Hooks
}

// ReadSet reads the set from dir (the global plugins directory; Node's
// loadPlugins scans no workspace directory) and db. A missing or empty
// directory is a known empty set without the database: Node's map is
// what loadPlugins scanned there.
func ReadSet(ctx context.Context, db *sql.DB, dir string) Set {
	_, list, err := scan(dir)
	if err != nil {
		return Set{Why: httpx.DeferWhy(err)}
	}
	if len(list) == 0 {
		return Set{Known: true}
	}
	if db == nil {
		return Set{Why: "no DB"}
	}
	states, err := rows(ctx, db)
	if err != nil {
		return Set{Why: "plugin rows"}
	}
	out := Set{Known: true}
	var whys []string
	for _, d := range list {
		id := d.id()
		// isEnabled = dbState?.enabled ?? true: a new plugin is enabled.
		if r := states[id]; r != nil && !r.Enabled {
			continue
		}
		stored, err := permissionStatuses(ctx, db, id)
		if err != nil {
			return Set{Why: "permission rows"}
		}
		manifest := map[string]bool{}
		perms, _ := d.m.Val("permissions").([]any)
		for _, p := range perms {
			if s, ok := p.(string); ok {
				manifest[s] = true
			}
		}
		// checkPermission: the stored record's status; a manifest
		// permission with no record is auto-granted by loadPlugins.
		granted := func(p string) bool {
			if st, ok := stored[p]; ok {
				return st == "granted"
			}
			return manifest[p]
		}
		out.Enabled = append(out.Enabled, id)
		// G46: a dormant plugin registered no hook and no tool when Node
		// last activated its code.
		e := dormantEntry(d)
		out.dormant = append(out.dormant, e)
		out.disks = append(out.disks, d)
		sig := permSig(stored)
		if r := states[id]; r != nil {
			sig += "\x00" + r.Settings // context.settings.get
		}
		out.sigs = append(out.sigs, sig)
		if e == nil {
			out.Hooks = true
			whys = append(whys, liveWhy(d)...)
			if granted("tools:register") {
				out.Tools = true
			}
		}
		if granted("providers:manage") {
			out.Providers = true
		}
	}
	sort.Strings(whys)
	out.HooksWhy = strings.Join(slices.Compact(whys), ", ")
	return out
}

// permissionStatuses is a plugin's stored permission records: permission
// → status (getPluginPermissions; one row per pair).
func permissionStatuses(ctx context.Context, q querier, pluginID string) (map[string]string, error) {
	rs, err := q.QueryContext(ctx, `SELECT permission, status FROM plugin_permissions WHERE plugin_id = ?`, pluginID)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	out := map[string]string{}
	for rs.Next() {
		var p, st string
		if err := rs.Scan(&p, &st); err != nil {
			return nil, err
		}
		out[p] = st
	}
	return out, rs.Err()
}

// NoneOnDisk: dir holds no plugin loadPlugins would load (missing, empty,
// or only folders it skips). False when Go cannot read it as Node would.
func NoneOnDisk(dir string) bool {
	_, list, err := scan(dir)
	return err == nil && len(list) == 0
}
