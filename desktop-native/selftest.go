package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"github.com/yetone/alma/desktop-native/internal/app"
	"github.com/yetone/alma/desktop-native/internal/nupdate"
	"github.com/yetone/alma/desktop-native/internal/sidecar"
)

// selfTest is `Alma --self-test [--allow-dev]` (PACKAGING.md): without a
// window, it starts the backend the app would start, in a sandbox (a
// temporary HOME and data dir, a free port, never attaching to a running
// Alma), checks /api/health, prints a JSON report and exits: 0 when the
// server answered. Without --allow-dev it fails unless the server is the
// one bundled in the app.
func selfTest(args []string) int {
	allowDev := false
	for i, a := range args {
		if a == "--allow-dev" {
			allowDev = true
		}
		if a == "--aumid" {
			return fa6SelfTestAUMID() // fa6_selftest.go
		}
		if a == "--update" && i+1 < len(args) {
			return selfTestUpdate(args[i+1])
		}
	}
	report := map[string]any{"ok": false}
	defer func() {
		b, _ := json.MarshalIndent(report, "", "  ")
		fmt.Println(string(b))
		// A Windows GUI executable has no console: the report goes to a
		// file as well when asked.
		if p := os.Getenv("ALMA_SELFTEST_REPORT"); p != "" {
			_ = os.WriteFile(p, append(b, '\n'), 0o644)
		}
	}()
	fail := func(err error) int {
		report["error"] = err.Error()
		return 1
	}

	exe, _ := os.Executable()
	report["exe"] = exe
	report["version"] = mygo.App.Version()
	if res, err := mygo.App.Path(mygo.PathResources); err == nil {
		report["resources"] = res
		if c, err := nupdate.Load(res, exe, mygo.App.Version()); err == nil {
			report["update"] = map[string]any{"feed": c.FeedURL(), "channel": c.Channel, "product": c.Product, "target": c.Target, "enabled": c.Enabled()}
		} else {
			report["update"] = err.Error()
		}
	}

	l, err := sidecar.Resolve()
	if err != nil {
		return fail(err)
	}
	report["server"] = map[string]any{"command": append([]string{l.Name}, l.Args...), "bundled": l.Bundled, "source": l.Source}
	if !l.Bundled && !allowDev {
		return fail(fmt.Errorf("the server is not the bundled one (%s); pass --allow-dev to accept it", l.Source))
	}

	sandbox := os.Getenv("ALMA_SELFTEST_DATA_DIR")
	if sandbox == "" {
		d, err := os.MkdirTemp("", "alma-selftest-")
		if err != nil {
			return fail(err)
		}
		defer os.RemoveAll(d)
		sandbox = d
	}
	home := filepath.Join(sandbox, "home")
	data := filepath.Join(sandbox, "data")
	for _, d := range []string{home, data} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return fail(err)
		}
	}
	report["sandbox"] = sandbox
	port, err := freePort()
	if err != nil {
		return fail(err)
	}
	report["port"] = port
	env := []string{
		"HOME=" + home, "USERPROFILE=" + home,
		"XDG_CONFIG_HOME=" + filepath.Join(home, ".config"), "XDG_DATA_HOME=" + filepath.Join(home, ".local", "share"),
		"APPDATA=" + filepath.Join(home, "AppData", "Roaming"), "LOCALAPPDATA=" + filepath.Join(home, "AppData", "Local"),
	}
	log, err := os.Create(filepath.Join(sandbox, "server.log"))
	if err != nil {
		return fail(err)
	}
	defer log.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	start := time.Now()
	s, err := sidecar.StartWith(ctx, sidecar.Options{Port: port, DataDir: data, Env: env, Output: log})
	if err != nil {
		log.Sync()
		if b, rerr := os.ReadFile(log.Name()); rerr == nil {
			report["serverLog"] = tail(string(b), 40)
		}
		return fail(err)
	}
	defer s.Stop()
	report["startupMs"] = time.Since(start).Milliseconds()

	resp, err := http.Get(s.BaseURL + "/api/health")
	if err != nil {
		return fail(err)
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()
	var health any
	if json.Unmarshal(body, &health) != nil {
		health = string(body)
	}
	report["health"] = map[string]any{"status": resp.StatusCode, "body": health}
	if resp.StatusCode != http.StatusOK {
		return fail(fmt.Errorf("/api/health: %s", resp.Status))
	}
	if l.Bundled {
		h, err := selfTestHandoffPage(exe)
		report["handoffPage"] = h
		if err != nil {
			return fail(err)
		}
		sw, err := selfTestServerWorkers(ctx, sidecar.BundleDir(exe))
		report["serverWorkers"] = sw
		if err != nil {
			return fail(err)
		}
		w, err := selfTestWhisper(ctx, sidecar.BundleDir(exe), env)
		report["whisper"] = w
		if err != nil {
			return fail(err)
		}
	}
	report["ok"] = true
	return 0
}

// selfTestHandoffPage: desktop → desktop remote connection opens the
// bundled connected.html (internal/app/handoff_window.go); a package
// without it, or without the scripts and styles it loads, cannot connect
// to another computer.
func selfTestHandoffPage(exe string) (string, error) {
	dir := app.HandoffPageInBundle(exe)
	if dir == "" {
		return "", errors.New("the project handoff page (connected.html) is not in the app")
	}
	b, err := os.ReadFile(filepath.Join(dir, "connected.html"))
	if err != nil {
		return dir, err
	}
	for _, m := range handoffAssetRe.FindAllStringSubmatch(string(b), -1) {
		ref := strings.TrimPrefix(strings.TrimPrefix(m[1], "./"), "/")
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(ref))); err != nil {
			return dir, fmt.Errorf("connected.html loads %s, which is not in the app", m[1])
		}
	}
	return dir, nil
}

var handoffAssetRe = regexp.MustCompile(`(?:src|href)="(\.?/?assets/[^"]+)"`)

// selfTestWorkerBundles are the worker bundles the server starts from
// beside lib/server.mjs (scripts/server-workers.ts; almapack's
// stage_workers_test.go checks the two lists agree).
var selfTestWorkerBundles = []string{
	"messageScan.worker.js",
	"embedding.worker.js",
	"whisper.worker.js",
	"jpegEncoder.worker.js",
	"presentationCompiler.worker.js",
	"presentationRenderer.worker.js",
	"presentationMaterialExtractor.worker.js",
}

// selfTestServerWorkers: the worker bundles the server starts from beside
// lib/server.mjs are there and parse as ESM under the bundled Node.
// Without embedding.worker.js (0.4.956–0.4.1190) local embedding models
// loaded on the server's main thread; without the presentation workers the
// presentation tools and previews failed.
func selfTestServerWorkers(ctx context.Context, bundle string) ([]string, error) {
	node := filepath.Join(bundle, "runtime", "node")
	if runtime.GOOS == "windows" {
		node += ".exe"
	}
	node = sidecar.Z1BundleNode(bundle, node)
	var found []string
	for _, name := range selfTestWorkerBundles {
		path := filepath.Join(bundle, "lib", name)
		if _, err := os.Stat(path); err != nil {
			return found, fmt.Errorf("the server's %s is not in the app: %w", name, err)
		}
		if out, err := exec.CommandContext(ctx, node, "--check", path).CombinedOutput(); err != nil {
			return found, fmt.Errorf("the server's %s does not parse under the bundled Node: %w: %s", name, err, tail(string(out), 5))
		}
		found = append(found, name)
	}
	return found, nil
}

// selfTestWhisper loads @fugood/whisper.node from the bundle the way speech
// input's helper does (internal/app/speech_whisper.go: the bundled Node,
// ALMA_WHISPER_MODULE = lib/node_modules/@fugood/whisper.node).
func selfTestWhisper(ctx context.Context, bundle string, env []string) (map[string]any, error) {
	node := filepath.Join(bundle, "runtime", "node")
	if runtime.GOOS == "windows" {
		node += ".exe"
	}
	node = sidecar.Z1BundleNode(bundle, node)
	module := filepath.Join(bundle, "lib", "node_modules", "@fugood", "whisper.node")
	r := map[string]any{"node": node, "module": module}
	cmd := exec.CommandContext(ctx, node, "-e", "require(process.env.ALMA_WHISPER_MODULE).loadWhisperModule().then(()=>console.log('ok'),e=>{console.error(String(e));process.exit(1)})")
	cmd.Env = append(append(os.Environ(), env...), "ALMA_WHISPER_MODULE="+module)
	out, err := cmd.CombinedOutput()
	r["output"] = strings.TrimSpace(string(out))
	if err != nil {
		return r, fmt.Errorf("whisper.node does not load from the bundle: %w", err)
	}
	r["loaded"] = true
	return r, nil
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

func tail(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// selfTestUpdate is `Alma --self-test --update <feed base URL>`: it runs
// the packaged updater against that feed (a local one in a test: http is
// accepted for loopback only) as "Download" in About does, prints what it
// staged and exits, after which the helper swaps the new app in.
func selfTestUpdate(feed string) int {
	report := map[string]any{"ok": false}
	defer func() {
		b, _ := json.MarshalIndent(report, "", "  ")
		fmt.Println(string(b))
		if p := os.Getenv("ALMA_SELFTEST_REPORT"); p != "" { // k2: Windows has no console
			_ = os.WriteFile(p, append(b, '\n'), 0o644)
		}
	}()
	exe, _ := os.Executable()
	res, err := mygo.App.Path(mygo.PathResources)
	if err != nil {
		report["error"] = err.Error()
		return 1
	}
	os.Setenv("ALMA_UPDATE_URL", feed)
	c, err := nupdate.Load(res, exe, mygo.App.Version())
	if err != nil {
		report["error"] = err.Error()
		return 1
	}
	report["current"], report["feed"], report["enabled"] = c.Version, c.FeedURL(), c.Enabled()
	report["kind"] = c.K2Kind // k2: "" zip swap, nsis, appimage
	u := &nupdate.Updater{Config: c}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	up, err := u.Check(ctx)
	if err != nil {
		report["error"] = err.Error()
		return 1
	}
	report["offered"] = up.Version
	var total int64
	if err := up.Install(ctx, func(done, n int64) { total = done }); err != nil {
		report["error"] = err.Error()
		return 1
	}
	report["downloaded"], report["staged"], report["ok"] = total, u.Staged(), true
	report["quit"] = ge1SelfTestQuit(u) // ge1_selftest.go
	return 0
}
