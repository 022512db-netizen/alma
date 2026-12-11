package server

// G295: the Node child's __dirname, process.resourcesPath and
// app.getAppPath() on Windows, so Bun's path (GET /api/bun/status, Go's own
// Bun runs) and the TTS status and paths an idle Windows server answers
// no longer wake Node for them. nodePaths keeps its Windows gate for its
// other callers, which are not ported to win32.
//
// Kill switch: ALMA_NODE_WIN_PATHS=1 (those answers are Node's again).

import (
	"os"
	"runtime"
	"strings"

	"github.com/yetone/alma/server-go/internal/skills"
)

// nodePathsWin is nodePaths on Windows: no EvalSymlinks (G293's
// nodeScriptDirsWin), variable names compared case-insensitively, and the
// app path the child's cwd as GetCurrentDirectory spells it (the child
// inherits this process's).
func (s *Server) nodePathsWin() (skills.NodePaths, bool) {
	if os.Getenv("ALMA_NODE_WIN_PATHS") == "1" {
		return skills.NodePaths{}, false
	}
	e := &orderedEnv{m: map[string]string{}}
	for _, kv := range s.nodeEnv {
		if k, v, _ := strings.Cut(kv, "="); k != "" {
			setFold(e, k, v)
		}
	}
	dirname, resources, ok := s.nodeScriptDirsWin(e)
	if !ok {
		return skills.NodePaths{}, false
	}
	p := skills.NodePaths{Dirname: dirname, ResourcesPath: resources, AppPath: getFold(e, "ALMA_APP_PATH")}
	if p.AppPath == "" {
		wd, err := os.Getwd()
		if err != nil {
			return skills.NodePaths{}, false
		}
		p.AppPath = wd
	}
	return p, true
}

// nodePathsOS is nodePaths, or nodePathsWin on Windows; the env reader
// beside it reads the child's variables as that platform names them.
func (s *Server) nodePathsOS() (skills.NodePaths, func(string) string, bool) {
	if runtime.GOOS == "windows" {
		p, ok := s.nodePathsWin()
		return p, s.nodeGetenvFold, ok
	}
	p, ok := s.nodePaths()
	return p, s.nodeGetenv, ok
}

// nodeGetenvOS reads the child's variables as its platform names them
// (case-insensitively on Windows).
func (s *Server) nodeGetenvOS() func(string) string {
	if runtime.GOOS == "windows" {
		return s.nodeGetenvFold
	}
	return s.nodeGetenv
}
