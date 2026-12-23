package plugins

// G46 (PLAN.md): dormant plugins. Node records, per activated plugin, the
// context calls that need its code running while nothing calls it (a hook,
// a tool, a status-bar item, a theme, UI shown while it activates:
// context.ts markPluginLive) and reports them with the commands the
// plugins registered (/__alma_go/plugin-live-node). A plugin Node activated
// with no such call is dormant: it only answers when one of its providers
// or commands is used, and each of those wakes Node, which activates it
// first (Go's prime waits for that). Go keeps the reports here, each under
// a fingerprint of the plugin's directory, so the same plugin's code is
// believed and a changed one is not: a plugin never reported, or changed
// since, is not dormant.
//
// Kill switch ALMA_NODE_GEN_LAZY_DORMANT=1 (every enabled plugin starts
// Node at launch, as before).

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// DormantKill is G46's kill switch.
func DormantKill() bool { return os.Getenv("ALMA_NODE_GEN_LAZY_DORMANT") == "1" }

// LiveEntry is what Node last reported of a plugin whose directory had
// fingerprint FP.
type LiveEntry struct {
	FP       string            `json:"fp"`
	Live     []string          `json:"live"`
	Commands []json.RawMessage `json:"commands"`
	// G361: Live leaves out the manifest's themes (a Node that says so in
	// its report). An entry without it may hold ui.theme.register from
	// that auto-register, which a report with it drops once.
	ManifestThemes bool `json:"manifestThemes,omitempty"`
	// G372: the themes the plugin's code registered while it activated
	// (ThemeRegistrationOptions, plain data), which Live leaves out when
	// CodeThemes; one registered later is still ui.theme.register.
	Themes     []json.RawMessage `json:"themes,omitempty"`
	CodeThemes bool              `json:"codeThemes,omitempty"`
}

// LiveStore keeps the reports in a file of the data directory.
type LiveStore struct {
	path    string
	mu      sync.Mutex
	loaded  bool
	entries map[string]*LiveEntry
}

var liveStore atomic.Pointer[LiveStore]

// SetLiveFile installs the store ("" removes it: nothing is dormant).
func SetLiveFile(path string) {
	if path == "" {
		liveStore.Store(nil)
		return
	}
	liveStore.Store(&LiveStore{path: path})
}

func (st *LiveStore) load() {
	if st.loaded {
		return
	}
	st.loaded = true
	st.entries = map[string]*LiveEntry{}
	b, err := os.ReadFile(st.path)
	if err != nil {
		return
	}
	var f struct {
		Plugins map[string]*LiveEntry `json:"plugins"`
	}
	if json.Unmarshal(b, &f) == nil && f.Plugins != nil {
		st.entries = f.Plugins
	}
}

func (st *LiveStore) save() error {
	b, err := json.Marshal(map[string]any{"version": 1, "plugins": st.entries})
	if err != nil {
		return err
	}
	tmp := st.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, st.path)
}

func (st *LiveStore) get(id string) *LiveEntry {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.load()
	return st.entries[id]
}

// LiveReport is one plugin of Node's report.
type LiveReport struct {
	ID   string
	Live []string
	// ManifestThemes: Node no longer counts the manifest's themes (G361).
	ManifestThemes bool
	// Themes are what its code registered at activation; CodeThemes: Node
	// reports them instead of counting them (G372).
	Themes     []json.RawMessage
	CodeThemes bool
}

// NoteLive records Node's report: each activated plugin's live calls (a
// union with what the same code was seen to make before) and, for every
// reported plugin, its commands as they are now.
func NoteLive(pluginsDir string, reports []LiveReport, commands []json.RawMessage) error {
	st := liveStore.Load()
	if st == nil {
		return nil
	}
	_, list, err := scan(pluginsDir)
	if err != nil {
		return err
	}
	dirs := map[string]string{}
	for _, d := range list {
		dirs[d.id()] = d.dir
	}
	byPlugin := map[string][]json.RawMessage{}
	for _, c := range commands {
		var head struct {
			PluginID string `json:"pluginId"`
		}
		if json.Unmarshal(c, &head) == nil {
			byPlugin[head.PluginID] = append(byPlugin[head.PluginID], c)
		}
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	st.load()
	changed := false
	for _, r := range reports {
		dir, ok := dirs[r.ID]
		if !ok {
			continue // not a plugin of the global directory
		}
		fp := Fingerprint(dir)
		if fp == "" {
			continue
		}
		e := &LiveEntry{FP: fp, Live: union(nil, r.Live), Commands: byPlugin[r.ID], ManifestThemes: r.ManifestThemes, Themes: r.Themes, CodeThemes: r.CodeThemes}
		if old := st.entries[r.ID]; old != nil && old.FP == fp {
			was := old.Live
			if (r.ManifestThemes && !old.ManifestThemes) || (r.CodeThemes && !old.CodeThemes) {
				was = dropLive(was, "ui.theme.register")
			}
			e.Live = union(was, r.Live)
		}
		if e.Commands == nil {
			e.Commands = []json.RawMessage{}
		}
		if old := st.entries[r.ID]; old == nil || !sameEntry(old, e) {
			st.entries[r.ID] = e
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return st.save()
}

func union(a, b []string) []string {
	set := map[string]bool{}
	for _, s := range a {
		set[s] = true
	}
	for _, s := range b {
		set[s] = true
	}
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// dropLive is live without kind.
func dropLive(live []string, kind string) []string {
	var out []string
	for _, k := range live {
		if k != kind {
			out = append(out, k)
		}
	}
	return out
}

func sameEntry(a, b *LiveEntry) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// dormantEntry is the report under which d is dormant: Node activated
// this plugin's current code and saw no live call. Nil: not dormant.
func dormantEntry(d *disk) *LiveEntry {
	st := liveStore.Load()
	if st == nil || DormantKill() {
		return nil
	}
	e := st.get(d.id())
	if e == nil || len(e.Live) > 0 || e.FP == "" || e.FP != Fingerprint(d.dir) {
		return nil
	}
	return e
}

// liveWhy says, for the boot wake (G350), why d is not dormant: a fixed
// word per kind of live call Node saw, or why its report is not believed.
// Never a plugin's id or anything else from its files.
func liveWhy(d *disk) []string {
	st := liveStore.Load()
	switch {
	case DormantKill():
		return []string{"dormant kill switch"}
	case st == nil:
		return []string{"no live store"}
	}
	e := st.get(d.id())
	switch {
	case e == nil || e.FP == "":
		return []string{"not reported"}
	case e.FP != Fingerprint(d.dir):
		return []string{"changed since report"}
	}
	var out []string
	for _, l := range e.Live {
		w := "other"
		switch {
		case l == "events.on" || l == "events.once":
			w = "hooks"
		case l == "tools.register":
			w = "tools"
		case l == "ui.createStatusBarItem":
			w = "status bar"
		case l == "ui.createToolbarButton":
			w = "toolbar button"
		case l == "ui.createPanel":
			w = "panel"
		case l == "ui.theme.register":
			w = "theme"
		case strings.HasPrefix(l, "ui."):
			w = "UI at launch"
		}
		out = append(out, w)
	}
	return out
}

// fingerprintCap bounds the walk: a bigger plugin is never dormant.
const fingerprintCap = 4000

// fingerprintTTL is how long a walk's answer is reused.
const fingerprintTTL = 5 * time.Second

type fpMemo struct {
	at time.Time
	fp string
}

var (
	fpMu   sync.Mutex
	fpSeen = map[string]fpMemo{}
)

// Fingerprint names a directory's contents by every entry's path, size,
// mode and modification time ("" when it cannot be read or is too big).
func Fingerprint(dir string) string {
	fpMu.Lock()
	if m, ok := fpSeen[dir]; ok && time.Since(m.at) < fingerprintTTL {
		fpMu.Unlock()
		return m.fp
	}
	fpMu.Unlock()
	fp := fingerprint(dir)
	fpMu.Lock()
	fpSeen[dir] = fpMemo{at: time.Now(), fp: fp}
	fpMu.Unlock()
	return fp
}

func fingerprint(dir string) string {
	h := sha256.New()
	n := 0
	err := filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if n++; n > fingerprintCap {
			return fs.ErrInvalid
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		fmt.Fprintf(h, "%s\x00%d\x00%d\x00%d\n", filepath.ToSlash(rel), info.Size(), info.Mode(), info.ModTime().UnixNano())
		return nil
	})
	if err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

// DormantCommands is GET /api/plugins/commands while Node is idle and every
// enabled plugin is dormant: the commands each registered, in scan order.
// ok=false when Go cannot tell.
func DormantCommands(set Set) ([]json.RawMessage, bool) {
	if !set.Known || set.Hooks {
		return nil, false
	}
	out := []json.RawMessage{}
	for _, e := range set.dormant {
		out = append(out, e.Commands...)
	}
	return out, true
}

// DormantKey names what a dormant plugin's answers (its provider and model
// lists) depend on outside Node: each enabled plugin's code, permissions,
// settings and storage under dataDir (its sign-ins). "" when some enabled
// plugin is not dormant or Go cannot tell.
func DormantKey(set Set, dataDir string) string {
	if !set.Known || set.Hooks || len(set.dormant) != len(set.Enabled) || len(set.sigs) != len(set.Enabled) {
		return ""
	}
	var b strings.Builder
	for i, id := range set.Enabled {
		e := set.dormant[i]
		if e == nil {
			return ""
		}
		fmt.Fprintf(&b, "%s\x00%s\x00%s", id, e.FP, set.sigs[i])
		for _, sub := range []string{"plugin-storage", "plugin-global-storage"} {
			st := "-"
			sd := filepath.Join(dataDir, sub, id)
			if _, err := os.Stat(sd); err == nil {
				if st = fingerprint(sd); st == "" {
					return ""
				}
			} else if !os.IsNotExist(err) {
				return ""
			}
			fmt.Fprintf(&b, "\x00%s", st)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// permSig names a plugin's stored permission records (keys sorted).
func permSig(stored map[string]string) string {
	b, _ := json.Marshal(stored)
	return string(b)
}
