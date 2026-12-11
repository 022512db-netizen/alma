package server

// G292: the Windows shell (electron/shellDetector.ts getShellInfo) in Go,
// so an idle Windows turn's prompt body carries turn-prompt.ts shellFact()
// instead of waking Node for it (every send on Windows did). Kill switch
// ALMA_NODE_WIN_SHELL=1: the prompt body is Node's, as before.

import (
	"context"
	"database/sql"
	"os"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/winshell"
)

// nodeGetenvFold is process.env[k] of the Node child on Windows, whose
// variable names are case-insensitive (PATH reads Path).
func (s *Server) nodeGetenvFold(k string) string {
	for i := len(s.nodeEnv) - 1; i >= 0; i-- {
		name, v, ok := strings.Cut(s.nodeEnv[i], "=")
		if ok && strings.EqualFold(name, k) {
			return v
		}
	}
	return ""
}

// winShellPref is the preference Node's process holds:
// configureWindowsShellPreference(parsed?.general?.windowsShell) of the
// stored settings, applied at start and after every settings write or
// reset. ok false when the row does not parse (Node keeps the preference
// it had, which Go cannot tell).
func winShellPref(ctx context.Context, db *sql.DB) (string, bool) {
	if db == nil {
		return "", false
	}
	var raw string
	switch err := db.QueryRowContext(ctx, `SELECT settings_data FROM app_settings WHERE id = 'default'`).Scan(&raw); {
	case err == sql.ErrNoRows:
		return winshell.Pref(nil), true
	case err != nil:
		return "", false
	}
	v, err := jsonx.Parse([]byte(raw))
	if err != nil {
		return "", false
	}
	var pref any
	if o, ok := jsonx.AsObject(v); ok {
		if g, ok := jsonx.AsObject(o.Val("general")); ok {
			pref = g.Val("windowsShell")
		}
	}
	return winshell.Pref(pref), true
}

// winShellFact is shellFact() on win32: {type, path, pwsh} of
// getShellInfo(), or why it is Node's.
func (s *Server) winShellFact(ctx context.Context, db *sql.DB, exists winshell.Exists) (*jsonx.Object, string) {
	if os.Getenv("ALMA_NODE_WIN_SHELL") == "1" {
		return nil, "the shell fact on Windows (ALMA_NODE_WIN_SHELL)"
	}
	pref, ok := winShellPref(ctx, db)
	if !ok {
		return nil, "the shell fact on Windows: settings unreadable"
	}
	sh := winshell.Resolve(pref, s.nodeGetenvFold, exists)
	o := jsonx.NewObject()
	o.Set("type", sh.Type)
	o.Set("path", sh.Path)
	o.Set("pwsh", winshell.IsPwsh(sh.Path))
	return o, ""
}

// winShellInfo is getShellInfo() on Windows for the subagent prompt (G298).
func (s *Server) winShellInfo(ctx context.Context) (winshell.Info, bool) {
	if os.Getenv("ALMA_NODE_WIN_SHELL") == "1" {
		return winshell.Info{}, false
	}
	pref, ok := winShellPref(ctx, s.DB())
	if !ok {
		return winshell.Info{}, false
	}
	return winshell.Resolve(pref, s.nodeGetenvFold, winshell.FileExists), true
}
