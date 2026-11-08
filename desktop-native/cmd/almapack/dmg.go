package main

import (
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// makeDMG writes app into a compressed disk image at dmg, laid out as
// mygo's own disk images are (third_party/mygo/cmd/mygo/dmg.go): the app
// beside a link to /Applications, in an icon-view window without toolbar
// or sidebar, with the app's icon as the volume's.
func makeDMG(app, dmg string) error {
	work, err := os.MkdirTemp(filepath.Dir(dmg), ".dmg-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)

	src := filepath.Join(work, "src")
	appName := filepath.Base(app)
	if err := os.Mkdir(src, 0o755); err != nil {
		return err
	}
	// ditto keeps the bundle exactly as signed; --noclone because hdiutil
	// sizes the image by blocks, which a clone does not take.
	if err := command("", nil, "/usr/bin/ditto", "--noclone", app, filepath.Join(src, appName)); err != nil {
		return err
	}
	if err := os.Symlink("/Applications", filepath.Join(src, "Applications")); err != nil {
		return err
	}
	if err := writeDSStore(filepath.Join(src, ".DS_Store"), appName); err != nil {
		return err
	}
	icon := filepath.Join(app, "Contents", "Resources", "AppIcon.icns")
	hasIcon := exists(icon)
	if hasIcon {
		if err := copyFile(icon, filepath.Join(src, ".VolumeIcon.icns"), 0o644); err != nil {
			return err
		}
	}

	rw := filepath.Join(work, "rw.dmg")
	if err := hdiutilRetrying("create", "-ov", "-volname", "Alma", "-srcfolder", src,
		"-fs", "HFS+", "-fsargs", "-c c=64,a=16,e=16", "-format", "UDRW", rw); err != nil {
		return err
	}
	mnt := filepath.Join(work, "mnt")
	if err := os.Mkdir(mnt, 0o755); err != nil {
		return err
	}
	disk, err := hdiutilAttach("-readwrite", "-noverify", "-noautoopen", "-nobrowse", "-mountpoint", mnt, rw)
	if err != nil {
		return err
	}
	attached := true
	defer func() {
		if attached {
			_ = exec.Command("/usr/bin/hdiutil", "detach", "-force", disk).Run()
		}
	}()
	if hasIcon {
		// kHasCustomIcon on the volume root, at offset 8 of FinderInfo.
		var info [32]byte
		info[8] = 0x04
		if err := command("", nil, "/usr/bin/xattr", "-wx", "com.apple.FinderInfo", hex.EncodeToString(info[:]), mnt); err != nil {
			return err
		}
	}
	_ = os.RemoveAll(filepath.Join(mnt, ".fseventsd"))
	_ = os.RemoveAll(filepath.Join(mnt, ".Trashes"))
	if err := hdiutilRetrying("detach", disk); err != nil {
		return err
	}
	attached = false

	os.Remove(dmg)
	// macOS 27's "hdiutil convert" fails with "Resource temporarily
	// unavailable" and points at "diskutil image create from"; older
	// systems have no such verb.
	if exec.Command("/usr/sbin/diskutil", "image", "create", "from", "-h").Run() == nil {
		return command("", nil, "/usr/sbin/diskutil", "image", "create", "from", "--format", "ULMO", rw, dmg)
	}
	return command("", nil, "/usr/bin/hdiutil", "convert", rw, "-format", "ULMO", "-ov", "-o", dmg)
}

// hdiutilAttach attaches an image and returns its whole-disk device.
func hdiutilAttach(args ...string) (string, error) {
	out, err := output("", "/usr/bin/hdiutil", append([]string{"attach"}, args...)...)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Fields(line); len(f) > 0 && strings.HasPrefix(f[0], "/dev/disk") {
			return f[0], nil
		}
	}
	return "", errors.New("hdiutil attach: no device attached\n" + out)
}

// hdiutilRetrying runs hdiutil again while it fails with "Resource busy"
// (Spotlight or an antivirus holding the image), waiting 2, 4, 8, 16s.
func hdiutilRetrying(args ...string) error {
	var err error
	for i := range 5 {
		if _, err = output("", "/usr/bin/hdiutil", args...); err == nil {
			return nil
		}
		if !strings.Contains(err.Error(), "Resource busy") {
			return err
		}
		if i < 4 {
			time.Sleep(time.Duration(2<<i) * time.Second)
		}
	}
	return err
}
