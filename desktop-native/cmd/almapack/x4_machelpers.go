package main

import (
	"debug/macho"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// The macOS helper apps origin's electron-builder.yml ships as
// extraResources: CalTool (calendar, EventKit), SimTool (iOS simulator
// live view), HapticTool (trackpad haptics) and Alma Computer Use. The server finds them at
// process.resourcesPath/<X>.app (ALMA_RESOURCES_PATH: alma-server/resources)
// and calendarDateSources.ts also at getAppPath()/caltool/CalTool.app
// (ALMA_APP_PATH: alma-server, which the sidecar sets), so CalTool is
// linked there too.

// x4MacHelper is one helper: its folder in the repo and its app.
type x4MacHelper struct{ dir, app string }

var x4MacHelpers = []x4MacHelper{
	{"caltool", "CalTool.app"},
	{"simtool", "SimTool.app"},
	{"haptictool", "HapticTool.app"},
	// Computer Use and Appshots (internal/asdaemon, the computer-use MCP
	// server): origin builds it in build:native-helpers.
	{"computer-use", "Alma Computer Use.app"},
}

// x4StageMacHelpers builds each helper from the repo's sources (its
// build.sh, in a copy under build/.pack/helpers, so the repo is not
// written) and stages it in srv/resources. A helper that does not build
// falls back to the repo's prebuilt app with a warning; with neither,
// packaging fails.
func (p *packer) x4StageMacHelpers(srv string) error {
	rs := filepath.Join(srv, "resources")
	for _, h := range x4MacHelpers {
		app, err := p.x4BuildMacHelper(h)
		if err != nil {
			prebuilt := filepath.Join(p.repo, h.dir, h.app)
			if !exists(filepath.Join(prebuilt, "Contents", "Info.plist")) {
				return fmt.Errorf("%s: %v, and the repo has no prebuilt %s (run `pnpm build:%s` there)", h.app, err, prebuilt, h.dir)
			}
			logf("warning: %s does not build (%v): shipping the repo's prebuilt %s", h.app, err, prebuilt)
			app = prebuilt
		}
		dst := filepath.Join(rs, h.app)
		if err := os.RemoveAll(dst); err != nil {
			return err
		}
		if err := copyTree(app, dst); err != nil {
			return fmt.Errorf("%s: %w", h.app, err)
		}
		logf("Staged %s", filepath.Join("alma-server", "resources", h.app))
	}
	link := filepath.Join(srv, "caltool", "CalTool.app")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		return err
	}
	os.Remove(link)
	return os.Symlink(filepath.Join("..", "resources", "CalTool.app"), link)
}

// x4BuildMacHelper runs a helper's build.sh in a copy of its folder and
// returns the app it made.
func (p *packer) x4BuildMacHelper(h x4MacHelper) (string, error) {
	if runtime.GOOS != "darwin" {
		return "", fmt.Errorf("building it needs macOS (swiftc/clang, lipo, codesign)")
	}
	src := filepath.Join(p.repo, h.dir)
	if !exists(filepath.Join(src, "build.sh")) {
		return "", fmt.Errorf("no %s", filepath.Join(src, "build.sh"))
	}
	work := filepath.Join(p.wt, "build", ".pack", "helpers", h.dir)
	if err := os.RemoveAll(work); err != nil {
		return "", err
	}
	for _, name := range []string{"build.sh", "Info.plist", "src"} {
		if from := filepath.Join(src, name); exists(from) {
			if err := copyTree(from, filepath.Join(work, name)); err != nil {
				return "", err
			}
		}
	}
	logf("Building %s from %s", h.app, src)
	if out, err := exec.Command("/bin/bash", filepath.Join(work, "build.sh")).CombinedOutput(); err != nil {
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		if len(lines) > 8 {
			lines = lines[len(lines)-8:]
		}
		return "", fmt.Errorf("build.sh: %v: %s", err, strings.Join(lines, " | "))
	}
	app := filepath.Join(work, h.app)
	if !exists(filepath.Join(app, "Contents", "Info.plist")) {
		return "", fmt.Errorf("build.sh made no %s", app)
	}
	return app, nil
}

// x4Config adds to the generated mygo.json on macOS what origin's
// electron-builder.yml has beyond what stage() writes: the local network
// usage description, and entitlementsInherit: every executable, library
// and code bundle among the resources is signed with the app's
// entitlements, as electron-builder signs them.
func (p *packer) x4Config(cfg map[string]any) error {
	if p.goos == "windows" {
		switch {
		case p.x4.signDryRun:
			delete(cfg, "windows") // ALMA_WIN_SIGN_COMMAND: a dry run signs nothing
		case p.x4.winSignCommand != "":
			cfg["windows"] = map[string]any{"signCommand": p.x4.winSignCommand}
		}
	}
	if p.goos != "darwin" {
		return nil
	}
	mac := cfg["macos"].(map[string]any)
	plist := mac["infoPlist"].(map[string]any)
	if _, ok := plist["NSLocalNetworkUsageDescription"]; !ok {
		plist["NSLocalNetworkUsageDescription"] = "Alma connects straight to your other computers on this network to use their agents, instead of going through the relay."
	}
	ent, _ := mac["entitlements"].(string)
	if ent == "" {
		return nil
	}
	res := filepath.Join(p.proj, "resources", p.goos+"-"+p.goarch)
	code, err := x4MacCode(res)
	if err != nil {
		return err
	}
	helpers, _ := mac["helperEntitlements"].(map[string]string)
	if helpers == nil {
		helpers = map[string]string{}
	}
	for _, name := range code {
		if _, ok := helpers[name]; !ok {
			helpers[name] = ent
		}
	}
	mac["helperEntitlements"] = helpers
	logf("Entitlements: %d executables, libraries and bundles among the resources inherit %s", len(helpers), filepath.Base(ent))
	return nil
}

// x4MacCode lists, by slash path in dir, the Mach-O files and the code
// bundles holding one, as mygo's signNestedCode finds them: links are not
// followed and hidden names are skipped.
func x4MacCode(dir string) ([]string, error) {
	var files, bundles []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == dir {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(dir, path)
		rel = filepath.ToSlash(rel)
		switch {
		case d.Type().IsRegular():
			if x4IsMachO(path) {
				files = append(files, rel)
			}
		case d.IsDir() && x4IsCodeBundle(path):
			bundles = append(bundles, rel)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := slices.Clone(files)
	for _, b := range bundles {
		if slices.ContainsFunc(files, func(f string) bool { return strings.HasPrefix(f, b+"/") }) {
			out = append(out, b)
		}
	}
	slices.Sort(out)
	return out, nil
}

func x4IsMachO(path string) bool {
	if f, err := macho.OpenFat(path); err == nil {
		f.Close()
		return true
	}
	if f, err := macho.Open(path); err == nil {
		f.Close()
		return true
	}
	return false
}

// x4IsCodeBundle is mygo's isBundle: a bundle that can hold code, with an
// Info.plist where codesign looks for it.
func x4IsCodeBundle(dir string) bool {
	switch strings.ToLower(filepath.Ext(dir)) {
	case ".app", ".appex", ".bundle", ".framework", ".plugin", ".xpc":
	default:
		return false
	}
	for _, plist := range []string{"Contents/Info.plist", "Resources/Info.plist", "Info.plist"} {
		if exists(filepath.Join(dir, filepath.FromSlash(plist))) {
			return true
		}
	}
	return false
}
