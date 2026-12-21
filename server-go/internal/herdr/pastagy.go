package herdr

// agy's past conversations (past-sessions.ts agyPastSessions): Antigravity
// keeps a summary of every conversation, with the folders it ran in, in
// conversation_summaries.db under its app data folder, so a conversation
// begun in a terminal, or closed without Archive, lists with the Claude
// and Codex ones and opens again with --resume (Discord: Cerk).

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"

	"github.com/yetone/alma/server-go/internal/store"
)

// agyFolderOf is the first of a conversation's workspace URIs that is one
// of these folders ("" when none is).
func agyFolderOf(uris string, folders map[string]bool) string {
	var list []string
	if json.Unmarshal([]byte(uris), &list) != nil {
		return ""
	}
	for _, u := range list {
		p, err := url.Parse(u)
		if err != nil || p.Scheme != "file" {
			continue
		}
		// file:///C:/x is C:\x on Windows.
		path := p.Path
		if len(path) > 2 && path[0] == '/' && path[2] == ':' {
			path = path[1:]
		}
		if f := filepath.Clean(filepath.FromSlash(path)); folders[f] {
			return f
		}
	}
	return ""
}

// AgyPastSessions is agyPastSessions: the agy conversations of these
// folders, newest first, by folder. A sub-agent's conversation is part of
// another one and is left out.
func AgyPastSessions(dirs, folders []string, now float64, limit int) map[string][]PastSession {
	out := map[string][]PastSession{}
	if len(folders) == 0 {
		return out
	}
	want := map[string]bool{}
	for _, f := range folders {
		want[filepath.Clean(f)] = true
	}
	seen := map[string]bool{}
	for _, dir := range dirs {
		file := filepath.Join(dir, "conversation_summaries.db")
		if _, err := os.Stat(file); err != nil {
			continue
		}
		func() {
			db, err := store.OpenReadOnly(file)
			if err != nil {
				return
			}
			defer db.Close()
			db.SetMaxOpenConns(1)
			updated := `CAST((julianday(last_modified_time) - 2440587.5) * 86400000 AS INTEGER)`
			rows, err := db.Query(`SELECT conversation_id, title, preview, workspace_uris, `+updated+` AS updated
                     FROM conversation_summaries WHERE parent_conversation_id = '' AND nesting_depth = 0 AND step_count > 0 AND `+updated+` >= ?
                     ORDER BY updated DESC`, now-PastMaxAgeMs)
			if err != nil {
				return // this folder's database can't be read
			}
			defer rows.Close()
			for rows.Next() {
				var id, title, preview, uris, upd any
				if rows.Scan(&id, &title, &preview, &uris, &upd) != nil {
					return
				}
				sid := pastSQLText(id)
				if sid == "" || seen[sid] {
					continue
				}
				seen[sid] = true
				folder := agyFolderOf(pastSQLText(uris), want)
				if folder == "" || len(out[folder]) >= limit {
					continue
				}
				t := pastSQLText(title)
				if t == "" {
					t = pastSQLText(preview)
				}
				if t = pastOneLine(t); t == "" {
					continue
				}
				out[folder] = append(out[folder], PastSession{Agent: "agy", Session: sid, Title: t, Updated: jsRound(pastSQLNum(upd))})
			}
		}()
	}
	return out
}
