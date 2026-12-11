package plugins

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// disk is one plugin scanPluginsDirectory finds: its directory
// (path.join(global, entry.name)) and its parsed manifest.
type disk struct {
	dir string
	m   *jsonx.Object
}

func (d *disk) id() string { s, _ := d.m.Val("id").(string); return s }

// readManifest is existsSync + parseManifest on dir/manifest.json:
// skip=true where Node skips the directory, ErrDefer where this port
// cannot tell what Node would do.
func readManifest(dir string) (m *jsonx.Object, skip bool, err error) {
	p := filepath.Join(dir, "manifest.json")
	st, err := os.Stat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, true, nil
	}
	if err != nil {
		return nil, false, httpx.DeferBecause("manifest stat")
	}
	if st.IsDir() {
		return nil, true, nil // readFileSync: EISDIR → null
	}
	if !st.Mode().IsRegular() {
		return nil, false, httpx.DeferBecause("manifest not a file")
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, false, httpx.DeferBecause("manifest unreadable")
	}
	m, vd := parseManifest(data)
	switch vd {
	case invalid:
		return nil, true, nil
	case unsure:
		return nil, false, httpx.DeferBecause(manifestUnsureWhy(data)) // G349
	}
	return m, false, nil
}

// scan is scanPluginsDirectory(global) by manifest id. Two directories
// with one id (Node's map keeps the first's position, the last's value)
// defer.
func scan(dir string) (map[string]*disk, []*disk, error) {
	byID := map[string]*disk{}
	ents, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return byID, nil, nil
	}
	if err != nil {
		return nil, nil, httpx.DeferBecause("plugins dir unreadable")
	}
	var list []*disk
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		d := filepath.Join(dir, e.Name())
		m, skip, err := readManifest(d)
		if err != nil {
			return nil, nil, err
		}
		if skip {
			continue
		}
		p := &disk{dir: d, m: m}
		if byID[p.id()] != nil {
			return nil, nil, httpx.DeferBecause("duplicate plugin id")
		}
		byID[p.id()] = p
		list = append(list, p)
	}
	return byID, list, nil
}

func strPtr(s string) *string { return &s }

func manifestIcon(m *jsonx.Object) *string {
	if s, ok := m.Val("icon").(string); ok {
		return &s
	}
	return nil
}

// presync writes what loadPlugins would write to the database for the
// plugins on disk — a row for a new plugin, and a granted record for each
// manifest permission not stored yet — so that when Node's loadPlugins
// runs it finds them all and writes nothing.
func presync(ctx context.Context, db *sql.DB, list []*disk) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	states, err := rows(ctx, tx)
	if err != nil {
		return err
	}
	now := nowISO()
	for _, d := range list {
		id := d.id()
		if states[id] == nil {
			if err := upsertState(ctx, tx, stateWrite{
				ID: id, Name: str0(d.m, "name"), Version: str0(d.m, "version"), Description: str0(d.m, "description"),
				Author: authorName(d.m), Icon: manifestIcon(d.m), Source: "global", SourcePath: d.dir,
				Manifest: jsonx.MarshalString(d.m), Enabled: true, Settings: "{}", InstalledAt: now, UpdatedAt: now,
			}); err != nil {
				return err
			}
		}
		have, err := permissionNames(ctx, tx, id)
		if err != nil {
			return err
		}
		perms, _ := d.m.Val("permissions").([]any)
		for _, p := range perms {
			s := p.(string)
			if have[s] {
				continue
			}
			have[s] = true
			if err := upsertPermission(ctx, tx, id, s, "granted", strPtr(now)); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func str0(o *jsonx.Object, k string) string { s, _ := o.Val(k).(string); return s }

// runtime is a plugin's in-memory state as Node's plugin host reports it
// (electron/go-b94-bridge.ts entry()): what activation, the plugin's own
// code and the host's bookkeeping change, plus a digest of the whole
// PluginInfo the host holds.
type runtime struct {
	ID          string
	Status      any
	Error       any // nil: no error key (or undefined)
	InstallURL  any // nil: undefined
	UpdatedAt   any
	Permissions any
	Digest      string
}

func parseRuntime(v any) (*runtime, bool) {
	o, ok := jsonx.AsObject(v)
	if !ok {
		return nil, false
	}
	id, ok1 := o.Val("id").(string)
	dg, ok2 := o.Val("digest").(string)
	if !ok1 || !ok2 {
		return nil, false
	}
	return &runtime{ID: id, Status: o.Val("status"), Error: o.Val("error"), InstallURL: o.Val("installUrl"),
		UpdatedAt: o.Val("updatedAt"), Permissions: o.Val("permissions"), Digest: dg}, true
}

// render builds the PluginInfo loadPlugins builds (and the host has since
// changed as rt says): the manifest and the paths from disk, enabled,
// settings and installedAt from the database row. ok=false when the
// result's digest is not the host's: Go's data and Node's object differ.
func render(rt *runtime, d *disk, r *row) (*jsonx.Object, bool) {
	if d == nil || r == nil {
		return nil, false
	}
	var settings any = jsonx.NewObject()
	if r.Settings != "" {
		v, err := jsonx.Parse([]byte(r.Settings))
		if err != nil {
			return nil, false
		}
		settings = v
	}
	m := d.m
	o := jsonx.NewObject()
	o.Set("id", rt.ID)
	o.Set("name", m.Val("name"))
	o.Set("version", m.Val("version"))
	o.Set("description", m.Val("description"))
	o.Set("author", m.Val("author"))
	if m.Has("icon") {
		o.Set("icon", m.Val("icon"))
	}
	o.Set("type", m.Val("type"))
	o.Set("source", "global")
	o.Set("sourcePath", d.dir)
	if rt.InstallURL != nil {
		o.Set("installUrl", rt.InstallURL)
	}
	o.Set("manifest", m)
	o.Set("status", rt.Status)
	o.Set("enabled", r.Enabled)
	o.Set("permissions", rt.Permissions)
	o.Set("settings", settings)
	o.Set("installedAt", r.InstalledAt)
	o.Set("updatedAt", rt.UpdatedAt)
	if rt.Error != nil {
		o.Set("error", rt.Error)
	}
	return o, digest(o) == rt.Digest
}

// digest is the host's: sha256 of JSON.stringify(plugin), hex.
func digest(v any) string {
	h := sha256.Sum256(jsonx.Marshal(v))
	return hex.EncodeToString(h[:])
}
