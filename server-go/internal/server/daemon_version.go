package server

import (
	"os"
	"path/filepath"
	"strings"
)

// serverVersion resolves the Alma server version for /api/health:
// ALMA_VERSION first, then server.mjs's "// alma-version: X" header, then
// almapack's VERSION file ("alma-server X") beside the bundle, and finally
// the binary's stamped BuildVersion.
func (s *Server) serverVersion() string {
	if v := strings.TrimSpace(s.nodeGetenv("ALMA_VERSION")); v != "" {
		return v
	}
	if v := bundleVersion(s.nodeScript); v != "" {
		return v
	}
	if v := versionFileVersion(s.nodeGetenv("ALMA_APP_PATH"), s.nodeScript); v != "" {
		return v
	}
	if v := strings.TrimSpace(s.cfg.BuildVersion); v != "" {
		return v
	}
	return ""
}

func versionFileVersion(appPath, nodeScript string) string {
	var candidates []string
	if appPath != "" {
		candidates = append(candidates, filepath.Join(appPath, "VERSION"))
	}
	if nodeScript != "" {
		dir := filepath.Dir(nodeScript)
		candidates = append(candidates, filepath.Join(dir, "VERSION"), filepath.Join(filepath.Dir(dir), "VERSION"))
	}
	for _, p := range candidates {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if v := parseVersionFile(string(b)); v != "" {
			return v
		}
	}
	return ""
}

func parseVersionFile(raw string) string {
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if v, ok := strings.CutPrefix(line, "alma-server "); ok {
			if v = strings.TrimSpace(v); v != "" {
				return v
			}
		}
	}
	// Bare single-line version file fallback.
	if first := strings.TrimSpace(strings.SplitN(raw, "\n", 2)[0]); first != "" && !strings.ContainsAny(first, " \t") {
		return first
	}
	return ""
}
