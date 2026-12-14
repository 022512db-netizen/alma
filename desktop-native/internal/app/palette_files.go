package app

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The palette's "Files in <project>" group: the open chat's workspace
// tree (the one the workspace dock loads), matched by matchProjectFiles
// (commandPaletteSearch.ts).

// palFile is one FileMatch.
type palFile struct {
	path, name, dir string
}

// palWorkspace is the open chat's workspace id
// (enableArtifacts && artifactWorkspaceId ? artifactWorkspaceId :
// workspaceId) and whether its tree lists hidden files
// (thread.metadata.showHiddenFiles).
func (a *App) palWorkspace() (id string, hidden bool) {
	t := a.threadByID(a.current)
	if t == nil {
		return "", false
	}
	switch {
	case t.EnableArtifacts && t.ArtifactWorkspaceID != nil && *t.ArtifactWorkspaceID != "":
		id = *t.ArtifactWorkspaceID
	case t.WorkspaceID != nil:
		id = *t.WorkspaceID
	}
	if len(t.Metadata) > 0 {
		var m struct {
			ShowHiddenFiles bool `json:"showHiddenFiles"`
		}
		_ = json.Unmarshal(t.Metadata, &m)
		hidden = m.ShowHiddenFiles
	}
	return id, hidden
}

// palLoadFiles fetches the tree when the palette opens over a chat with a
// workspace. The last answer for the same workspace stays meanwhile.
func (a *App) palLoadFiles() {
	s := &a.pal
	id, hidden := a.palWorkspace()
	key := id
	if hidden {
		key += "\x00h"
	}
	if id == "" {
		s.filesKey, s.files, s.filesPath = "", nil, ""
		s.gen++
		return
	}
	if key != s.filesKey {
		s.files, s.filesPath = nil, ""
		s.gen++
	}
	s.filesKey = key
	cl := a.client
	if cl == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
		defer cancel()
		res, err := cl.PalWorkspaceFiles(ctx, id, hidden)
		if err != nil {
			return // the dock logs it; the palette just has no files group
		}
		a.update(func() {
			if a.pal.filesKey != key {
				return
			}
			a.pal.files, a.pal.filesPath = res.Files, res.WorkspacePath
			a.pal.gen++
		})
	}()
}

// palMatchFiles is matchProjectFiles(tree, query, 8).
func palMatchFiles(tree []api.PalFileNode, query string, limit int) []palFile {
	terms := strings.Fields(strings.ToLower(query))
	if len(terms) == 0 {
		return nil
	}
	first := terms[0]
	type scored struct {
		m    palFile
		rank int
	}
	var out []scored
	var walk func(nodes []api.PalFileNode)
	walk = func(nodes []api.PalFileNode) {
		for i := range nodes {
			n := &nodes[i]
			if n.Type == "directory" {
				walk(n.Children)
				continue
			}
			rel := strings.ReplaceAll(n.Path, `\`, "/")
			lower := strings.ToLower(rel)
			ok := true
			for _, t := range terms {
				if !strings.Contains(lower, t) {
					ok = false
					break
				}
			}
			if !ok {
				continue
			}
			name := strings.ToLower(n.Name)
			rank := 3
			switch {
			case name == first:
				rank = 0
			case strings.HasPrefix(name, first):
				rank = 1
			case strings.Contains(name, first):
				rank = 2
			}
			dir := ""
			if slash := strings.LastIndex(rel, "/"); slash > 0 {
				dir = rel[:slash]
			}
			out = append(out, scored{palFile{path: n.Path, name: n.Name, dir: dir}, rank})
		}
	}
	walk(tree)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].rank != out[j].rank {
			return out[i].rank < out[j].rank
		}
		return len(out[i].m.path) < len(out[j].m.path)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	res := make([]palFile, len(out))
	for i := range out {
		res[i] = out[i].m
	}
	return res
}

// palProjectName is the workspace folder's name (the last path segment,
// trailing separators dropped).
func palProjectName(path string) string {
	path = strings.TrimRight(path, `/\`)
	if i := strings.LastIndexAny(path, `/\`); i >= 0 {
		return path[i+1:]
	}
	return path
}
