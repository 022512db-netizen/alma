//go:build linux

package nupdate

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func init() { sl1Role = sl1App }

// sl1App is the test binary as the AppRun of a real type 2 AppImage: it
// counts its generation, and until the last one it "updates" as Alma does
// on Linux — the next AppImage in a work dir beside $APPIMAGE, the real
// k2AppImageHelper started detached, "relaunch" armed — and exits. The
// last generation stays up, as the relaunched Alma would.
func sl1App() int {
	dir := os.Getenv("SL1_DIR")
	if os.Getenv("SL1_SWEEP") == "1" {
		KeepInheritedFDs() // what main does first
	}
	b, _ := os.ReadFile(filepath.Join(dir, "gen"))
	gen, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	gen++
	os.WriteFile(filepath.Join(dir, "gen"), []byte(strconv.Itoa(gen)), 0o644)
	gens, _ := strconv.Atoi(os.Getenv("SL1_GENS"))
	if gen >= gens {
		os.WriteFile(filepath.Join(dir, "done"), nil, 0o644)
		for i := 0; i < 600; i++ {
			if _, err := os.Stat(filepath.Join(dir, "stop")); err == nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		return 0
	}
	target := os.Getenv("APPIMAGE")
	if target == "" {
		return 3
	}
	parent := filepath.Dir(target)
	work, err := os.MkdirTemp(parent, "."+filepath.Base(target)+".update-")
	if err != nil {
		return 4
	}
	img := filepath.Join(work, "new.AppImage")
	if err := sl1Copy(os.Getenv("SL1_IMAGE"), img, 0o755); err != nil {
		return 5
	}
	script := filepath.Join(work, "swap.sh")
	os.WriteFile(script, []byte(k2AppImageHelper), 0o755)
	os.WriteFile(filepath.Join(work, "relaunch"), nil, 0o644)
	cmd := exec.Command("/bin/sh", script, strconv.Itoa(os.Getpid()), target, img, work, target)
	cmd.Dir = parent
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return 6
	}
	return 0
}

func sl1Copy(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// sl1Stubs lists the processes running the AppImage at path that was
// replaced (exe "<path> (deleted)"): an old version's runtime still serving
// its mount.
func sl1Stubs(path string) []int {
	var pids []int
	ents, _ := os.ReadDir("/proc")
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		if exe, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid)); err == nil && exe == path+" (deleted)" {
			pids = append(pids, pid)
		}
	}
	return pids
}

// TestKeepInheritedFDsAppImageE2E runs three self-updates of a real
// AppImage over FUSE (ALMA_E2E_APPIMAGE_RUNTIME: the type 2 runtime
// almapack embeds; needs mksquashfs, /dev/fuse and fusermount3). Without
// KeepInheritedFDs every replaced AppImage's runtime stays alive, as Kano
// saw one per update; with it none does.
func TestKeepInheritedFDsAppImageE2E(t *testing.T) {
	runtime := os.Getenv("ALMA_E2E_APPIMAGE_RUNTIME")
	if runtime == "" {
		t.Skip("ALMA_E2E_APPIMAGE_RUNTIME is not set")
	}
	mksquashfs, err := exec.LookPath("mksquashfs")
	if err != nil {
		t.Skip("no mksquashfs")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t0 := t.TempDir()
	appDir := filepath.Join(t0, "AppDir")
	os.MkdirAll(appDir, 0o755)
	if err := sl1Copy(self, filepath.Join(appDir, "AppRun"), 0o755); err != nil {
		t.Fatal(err)
	}
	sfs := filepath.Join(t0, "app.squashfs")
	if out, err := exec.Command(mksquashfs, appDir, sfs, "-root-owned", "-noappend", "-quiet").CombinedOutput(); err != nil {
		t.Fatalf("mksquashfs: %v %s", err, out)
	}
	image := filepath.Join(t0, "pristine.AppImage")
	{
		rt, err := os.ReadFile(runtime)
		if err != nil {
			t.Fatal(err)
		}
		fs, err := os.ReadFile(sfs)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(image, append(rt, fs...), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	const gens = 4 // three updates
	for _, sweep := range []bool{false, true} {
		t.Run(fmt.Sprintf("sweep=%v", sweep), func(t *testing.T) {
			dir := filepath.Join(t0, fmt.Sprintf("run-%v", sweep))
			os.MkdirAll(filepath.Join(dir, "install"), 0o755)
			app := filepath.Join(dir, "install", "Alma.AppImage")
			if err := sl1Copy(image, app, 0o755); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(app)
			cmd.Env = append(os.Environ(), "SL1_ROLE=app", "SL1_DIR="+dir, "SL1_IMAGE="+image,
				"SL1_GENS="+strconv.Itoa(gens), "SL1_SWEEP="+map[bool]string{true: "1", false: "0"}[sweep])
			// A file, not a pipe: the runtime's FUSE process keeps the
			// launcher's stdout, and a leaked one never closes it.
			logf, err := os.Create(filepath.Join(dir, "launch.log"))
			if err != nil {
				t.Fatal(err)
			}
			cmd.Stdout, cmd.Stderr = logf, logf
			err = cmd.Run()
			logf.Close()
			if err != nil {
				out, _ := os.ReadFile(filepath.Join(dir, "launch.log"))
				t.Fatalf("first launch: %v %s", err, out)
			}
			defer func() {
				os.WriteFile(filepath.Join(dir, "stop"), nil, 0o644)
				time.Sleep(time.Second)
				for _, pid := range sl1Stubs(app) { // ours: the path is in this test's temp dir
					if p, err := os.FindProcess(pid); err == nil {
						p.Kill()
					}
				}
			}()
			deadline := time.Now().Add(60 * time.Second)
			for {
				if _, err := os.Stat(filepath.Join(dir, "done")); err == nil {
					break
				}
				if time.Now().After(deadline) {
					g, _ := os.ReadFile(filepath.Join(dir, "gen"))
					t.Fatalf("generation %s never got to %d", g, gens)
				}
				time.Sleep(100 * time.Millisecond)
			}
			var stubs []int
			for i := 0; i < 50; i++ { // a released runtime exits within moments of EPIPE
				if stubs = sl1Stubs(app); len(stubs) == 0 {
					break
				}
				time.Sleep(100 * time.Millisecond)
			}
			for _, pid := range stubs {
				w, _ := os.ReadFile(fmt.Sprintf("/proc/%d/wchan", pid))
				t.Logf("old runtime %d waits in %s", pid, w)
			}
			t.Logf("sweep=%v: %d replaced AppImage runtime(s) still alive after %d updates: %v", sweep, len(stubs), gens-1, stubs)
			if sweep && len(stubs) != 0 {
				t.Fatalf("with KeepInheritedFDs, %d old runtime(s) still alive: %v", len(stubs), stubs)
			}
			if !sweep && len(stubs) != gens-1 {
				t.Fatalf("without KeepInheritedFDs, want the leak this test guards (%d old runtimes), got %d: the harness no longer reproduces it", gens-1, len(stubs))
			}
		})
	}
}
