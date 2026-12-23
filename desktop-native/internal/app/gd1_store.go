package app

// electron/remoteLaunchStore.ts: `remoteLaunch` read and written straight
// from the settings row of <userData>/chat_threads.db (app_settings, id
// 'default', settings_data JSON), without starting the backend: a
// client-only computer decides what to open before (and instead of)
// starting its own Alma backend. The row is the one the backend and the
// Electron app use, so a choice made in either carries over. Go has no
// SQLite here; the backend's own Node runs the same better-sqlite3 calls.
// Once the backend runs, writes go through it (POST /api/remote-launch,
// server-patches/gd1-remote-launch.patch: APIServer.patchRemoteLaunch).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/yetone/alma/desktop-native/internal/sidecar"
)

// gd1Script is readSettingsJsonDirect ("read": the JSON or nothing) and
// patchRemoteLaunchDirect ("patch": 1 when an existing row was patched,
// else 0) of remoteLaunchStore.ts, with patchRemoteLaunchJson; "merge" is
// patch for the settings as a whole (gd1_client_settings.go), merged as
// PUT /api/settings merges them, and read from stdin: it can hold the
// proxy's password, and every process can list another's arguments.
const gd1Script = `const fs = require('fs');
const { createRequire } = require('module');
const [mode, dbPath, base, patchArg] = process.argv.slice(1);
if (!fs.existsSync(dbPath)) { process.stdout.write(mode === 'read' ? '' : '0'); process.exit(0); }
const Database = createRequire(base)('better-sqlite3');
let db = null;
try {
  db = new Database(dbPath, { readonly: mode === 'read', fileMustExist: true });
  db.pragma('busy_timeout = 3000');
  const row = db.prepare("SELECT settings_data FROM app_settings WHERE id = 'default'").get();
  if (mode === 'read') {
    process.stdout.write(row && typeof row.settings_data === 'string' ? row.settings_data : '');
  } else if (!row) {
    process.stdout.write('0');
  } else {
    let data = {};
    try {
      const parsed = JSON.parse(row.settings_data);
      if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) data = parsed;
    } catch (e) {
      if (mode === 'merge') throw e; // never a row of the patch alone
    }
    const obj = (v) => !!v && typeof v === 'object' && !Array.isArray(v);
    const merge = (to, from) => {
      const out = { ...to };
      for (const k of Object.keys(from)) out[k] = obj(from[k]) && obj(out[k]) ? merge(out[k], from[k]) : from[k];
      return out;
    };
    const current = data.remoteLaunch && typeof data.remoteLaunch === 'object' && !Array.isArray(data.remoteLaunch) ? data.remoteLaunch : {};
    if (mode === 'merge') data = merge(data, JSON.parse(fs.readFileSync(0, 'utf8')));
    else data.remoteLaunch = { ...current, ...JSON.parse(patchArg) };
    db.prepare("UPDATE app_settings SET settings_data = ?, updated_at = ? WHERE id = 'default'").run(JSON.stringify(data), new Date().toISOString());
    process.stdout.write('1');
  }
} finally {
  if (db) db.close();
}
`

// gd1Store is where the settings row lives and the Node that reaches it
// (tests point both elsewhere).
type gd1Store struct {
	dbPath string
	node   func() (*sidecar.Gd1Node, error)
}

var gd1StoreFn = func() *gd1Store {
	return &gd1Store{dbPath: gd1SettingsDBPath(sidecar.Gd1DataDir()), node: sidecar.Gd1ResolveNode}
}

// gd1SettingsDBPath is settingsDbPath.
func gd1SettingsDBPath(userData string) string { return filepath.Join(userData, "chat_threads.db") }

func (s *gd1Store) run(mode, patch string) (string, error) {
	if _, err := os.Stat(s.dbPath); err != nil {
		return "", nil // fresh install: no settings yet
	}
	n, err := s.node()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	args := []string{"-e", gd1Script, mode, s.dbPath, n.Require}
	if patch != "" && mode != "merge" {
		args = append(args, patch)
	}
	cmd := exec.CommandContext(ctx, n.Name, args...)
	if mode == "merge" {
		cmd.Stdin = strings.NewReader(patch)
	}
	cmd.Env = append(append(os.Environ(), n.Env...), "ELECTRON_RUN_AS_NODE=1")
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	gd1HideConsole(cmd)
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if i := strings.LastIndex(msg, "\n"); i >= 0 && len(msg) > 400 {
			msg = msg[i+1:]
		}
		if msg == "" {
			return "", err
		}
		return "", errors.New(msg)
	}
	return out.String(), nil
}

// readJSON is readSettingsJsonDirect: the stored settings JSON, or "" (a
// fresh install, no table yet, or a locked file).
func (s *gd1Store) readJSON() string {
	js, err := s.run("read", "")
	if err != nil {
		log.Printf("[RemoteLaunch] Could not read settings: %v", err)
		return ""
	}
	return js
}

// patch is patchRemoteLaunchDirect: only an existing settings row is
// patched; a computer that never ran Alma locally has nothing to keep.
func (s *gd1Store) patch(patch map[string]any) bool {
	b, _ := json.Marshal(patch)
	out, err := s.run("patch", string(b))
	if err != nil {
		log.Printf("[RemoteLaunch] Could not save launch settings: %v", err)
		return false
	}
	return out == "1"
}

// merge writes patch into the settings row, reporting whether there is one.
func (s *gd1Store) merge(patch map[string]any) (bool, error) {
	b, err := json.Marshal(patch)
	if err != nil {
		return false, err
	}
	out, err := s.run("merge", string(b))
	if err != nil {
		log.Printf("[RemoteLaunch] Could not save settings: %v", err)
		return false, err
	}
	return out == "1", nil
}
