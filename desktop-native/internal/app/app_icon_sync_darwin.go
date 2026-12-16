//go:build darwin

package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const appIconLSRegister = "/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister"

// argv[0] = bundle path, argv[1] = image path or ” to restore the bundle's own icon.
const appIconSetJXA = `
ObjC.import('AppKit');
function run(argv) {
    var img = argv[1] ? $.NSImage.alloc.initWithContentsOfFile(argv[1]) : $();
    if (argv[1] && (!img || img.isNil())) return 'no-image';
    return $.NSWorkspace.sharedWorkspace.setIconForFileOptions(img, argv[0], 0) ? 'ok' : 'failed';
}
`

func appIconHasMarker(bundle string) bool {
	_, err := os.Stat(filepath.Join(bundle, "Icon\r"))
	return err == nil
}

// appIconSyncOS is syncBundleIcon: packaged only (running from an .app).
func appIconSyncOS(key string, force bool) {
	bundle := gwmOwnBundlePath()
	if bundle == "" {
		return
	}
	custom := key == "alt1"
	stamp := appIconBundleStamp(key)
	if !force {
		applied := ""
		if b, err := os.ReadFile(appIconStampPath()); err == nil {
			applied = strings.TrimSpace(string(b))
		}
		if !appIconBundleNeedsApply(custom, appIconHasMarker(bundle), applied, stamp) {
			return
		}
	}
	apply := func() {
		if appIconSetBundle(bundle, appIconFile(key)) {
			_ = os.WriteFile(appIconStampPath(), []byte(stamp), 0o644)
		}
	}
	if force {
		go apply()
	} else {
		// Right after an update the installer is still registering the
		// bundle with LaunchServices; later keeps ours from being overwritten.
		time.AfterFunc(appIconBundleDelay, apply)
	}
}

// appIconSetBundle is setBundleIcon: icon "" restores the bundle's own.
func appIconSetBundle(bundle, icon string) bool {
	if icon == "" && !appIconHasMarker(bundle) {
		return true
	}
	if unix.Access(bundle, unix.W_OK) != nil {
		fmt.Fprintln(os.Stderr, "[AppIcon] App bundle is not writable, skipping Launchpad icon:", bundle)
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/osascript", "-l", "JavaScript", "-e", appIconSetJXA, bundle, icon)
	cmd.Env = darwinHelperEnv(nil)
	out, err := cmd.Output()
	if r := strings.TrimSpace(string(out)); err != nil || r != "ok" {
		fmt.Fprintln(os.Stderr, "[AppIcon] Could not set bundle icon:", r, err)
		return false
	}
	// Launchpad caches icons per bundle; re-registering picks up the change.
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = exec.CommandContext(ctx, appIconLSRegister, "-f", bundle).Run()
	}()
	return true
}
