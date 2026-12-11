package server

// G7 part 6c(b) group 2: the skills env (where the bundled skills live,
// after the one-time legacy cleanup) from Go. A lazy launch answers it
// itself; otherwise Node's answer is compared with Go's.

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"runtime"

	"github.com/yetone/alma/server-go/internal/skills"
)

// skillsEnvInGo: a lazy launch's skills env is Go's.
func skillsEnvInGo() bool {
	return os.Getenv("ALMA_NODE_GEN_SKILLS_ENV") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}

// nodePaths are the headless entry's process.resourcesPath, __dirname
// and app.getAppPath() (electron/headless/server-entry.ts locateResources,
// scripts/build-server.ts's banner, electron-shim.ts); ok false when Go
// cannot tell them.
func (s *Server) nodePaths() (skills.NodePaths, bool) {
	if s.nodeScript == "" || runtime.GOOS == "windows" {
		return skills.NodePaths{}, false
	}
	script, err := filepath.Abs(s.nodeScript)
	if err != nil {
		return skills.NodePaths{}, false
	}
	if script, err = filepath.EvalSymlinks(script); err != nil { // import.meta.url is the real path
		return skills.NodePaths{}, false
	}
	here := filepath.Dir(script)
	p := skills.NodePaths{Dirname: here}
	res := s.nodeGetenv("ALMA_RESOURCES_PATH")
	if res == "" {
		res = filepath.Join(here, "..", "resources")
	}
	if _, err := os.Stat(res); err == nil {
		p.ResourcesPath = res
	}
	if p.AppPath = s.nodeGetenv("ALMA_APP_PATH"); p.AppPath == "" {
		wd, err := os.Getwd()
		if err != nil {
			return skills.NodePaths{}, false
		}
		if wd, err = filepath.EvalSymlinks(wd); err != nil { // getcwd(3) is physical
			return skills.NodePaths{}, false
		}
		p.AppPath = wd
	}
	return p, true
}

// skillsEnvBridge is the skills service's bridge with SkillsEnv in Go.
type skillsEnvBridge struct {
	skills.Bridge
	s *Server
}

func (b skillsEnvBridge) SkillsEnv(ctx context.Context) (string, error) {
	p, _, ok := b.s.nodePathsOS() // G297: Windows too
	dir := ""
	if ok {
		dir = skills.ResolveBundledDir(p)
	}
	if ok && b.s.lazy() && skillsEnvInGo() {
		if b.s.Skills != nil {
			b.s.Skills.CleanupLegacyBundled(dir)
		}
		log.Printf("[GoSkills] env from Go: bundled dir %q", dir)
		return dir, nil
	}
	nd, err := b.Bridge.SkillsEnv(ctx)
	if err != nil {
		return nd, err
	}
	switch {
	case !ok:
		log.Printf("[GoSkills] env not compared (Node's paths unknown)")
	case nd == dir:
		log.Printf("[GoSkills] env agrees with Go (%q)", dir)
	default:
		log.Printf("[GoSkills] env mismatch: Go %q, Node %q", dir, nd)
	}
	return nd, nil
}
