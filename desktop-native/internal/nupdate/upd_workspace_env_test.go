package nupdate

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestLinuxRelaunchHelpersPreserveCompositorEnv guards the Linux post-update
// OS workspace restore requirement: AppImage, package (.deb/.rpm/Arch), and
// generic Unix relaunch helpers must pass compositor IPC environment variables
// through to the relaunched app process while AppImage still strips its own
// APPIMAGE/APPDIR/ARGV0/OWD vars.
func TestLinuxRelaunchHelpersPreserveCompositorEnv(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell helpers")
	}

	wantEnv := map[string]string{
		"HYPRLAND_INSTANCE_SIGNATURE": "sig-omarchy-123",
		"SWAYSOCK":                    "/run/user/1000/sway-ipc.sock",
		"NIRI_SOCKET":                 "/run/user/1000/niri.sock",
		"WAYLAND_DISPLAY":             "wayland-1",
		"DISPLAY":                     ":0",
		"XDG_RUNTIME_DIR":             "/run/user/1000",
		"DBUS_SESSION_BUS_ADDRESS":    "unix:path=/run/user/1000/bus",
	}

	baseEnv := func(extra ...string) []string {
		// Strip any existing copies of keys we're testing so values are deterministic.
		drop := map[string]bool{
			"APPIMAGE": true, "APPDIR": true, "ARGV0": true, "OWD": true,
		}
		for k := range wantEnv {
			drop[k] = true
		}
		var out []string
		for _, kv := range os.Environ() {
			if k, _, ok := strings.Cut(kv, "="); ok && drop[k] {
				continue
			}
			out = append(out, kv)
		}
		for k, v := range wantEnv {
			out = append(out, k+"="+v)
		}
		return append(out, extra...)
	}

	makeFakeApp := func(t *testing.T, path, outFile string) {
		t.Helper()
		script := "#!/bin/sh\n" +
			"env > '" + outFile + ".tmp'\n" +
			"mv '" + outFile + ".tmp' '" + outFile + "'\n"
		if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	parseEnvFile := func(t *testing.T, path string) map[string]string {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			b, err := os.ReadFile(path)
			if err == nil {
				got := map[string]string{}
				for _, line := range strings.Split(string(b), "\n") {
					if k, v, ok := strings.Cut(line, "="); ok {
						got[k] = v
					}
				}
				return got
			}
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for relaunched app output %s", path)
			}
			time.Sleep(25 * time.Millisecond)
		}
	}

	assertCompositorEnv := func(t *testing.T, got map[string]string) {
		t.Helper()
		for k, want := range wantEnv {
			if got[k] != want {
				t.Errorf("env %s = %q, want %q", k, got[k], want)
			}
		}
	}

	spawnDummyPID := func(t *testing.T) (int, func()) {
		t.Helper()
		p := exec.Command("/bin/sh", "-c", "sleep 30")
		if err := p.Start(); err != nil {
			t.Fatal(err)
		}
		done := false
		stop := func() {
			if done {
				return
			}
			done = true
			_ = p.Process.Kill()
			_ = p.Wait()
		}
		t.Cleanup(stop)
		return p.Process.Pid, stop
	}

	t.Run("k2AppImageHelper", func(t *testing.T) {
		dir := t.TempDir()
		work := filepath.Join(dir, "work")
		if err := os.MkdirAll(work, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(work, "relaunch"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		helper := filepath.Join(work, "helper.sh")
		if err := os.WriteFile(helper, []byte(k2AppImageHelper), 0o755); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(dir, "Alma.AppImage")
		newImg := filepath.Join(work, "new.AppImage")
		envOut := filepath.Join(dir, "env.txt")
		if err := os.WriteFile(target, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		makeFakeApp(t, newImg, envOut)

		pid, stopDummy := spawnDummyPID(t)
		cmd := exec.Command("/bin/sh", helper, strconv.Itoa(pid), target, newImg, work, target)
		cmd.Env = baseEnv(
			"APPIMAGE=/old/Alma.AppImage",
			"APPDIR=/tmp/.mount_Alma",
			"ARGV0=Alma",
			"OWD=/home/user",
		)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		stopDummy()
		if err := cmd.Wait(); err != nil {
			t.Fatalf("k2AppImageHelper failed: %v", err)
		}
		got := parseEnvFile(t, envOut)
		assertCompositorEnv(t, got)
		for _, stripped := range []string{"APPIMAGE", "APPDIR", "ARGV0", "OWD"} {
			if _, ok := got[stripped]; ok {
				t.Errorf("k2AppImageHelper did not strip %s", stripped)
			}
		}
	})

	t.Run("x4PackageHelper", func(t *testing.T) {
		dir := t.TempDir()
		work := filepath.Join(dir, "work")
		if err := os.MkdirAll(work, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(work, "relaunch"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(work, "run.sh"), []byte("#!/bin/bash\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		helper := filepath.Join(work, "helper.sh")
		if err := os.WriteFile(helper, []byte(x4PackageHelper), 0o755); err != nil {
			t.Fatal(err)
		}
		exe := filepath.Join(dir, "alma")
		envOut := filepath.Join(dir, "env.txt")
		makeFakeApp(t, exe, envOut)
		fakeSudo := filepath.Join(dir, "fake-sudo")
		if err := os.WriteFile(fakeSudo, []byte("#!/bin/sh\nexec \"$@\"\n"), 0o755); err != nil {
			t.Fatal(err)
		}

		pid, stopDummy := spawnDummyPID(t)
		cmd := exec.Command("/bin/sh", helper, strconv.Itoa(pid), work, exe, fakeSudo)
		cmd.Env = baseEnv()
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		stopDummy()
		if err := cmd.Wait(); err != nil {
			t.Fatalf("x4PackageHelper failed: %v", err)
		}
		assertCompositorEnv(t, parseEnvFile(t, envOut))
	})

	t.Run("unixHelper", func(t *testing.T) {
		dir := t.TempDir()
		work := filepath.Join(dir, "work")
		if err := os.MkdirAll(work, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(work, "relaunch"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		helper := filepath.Join(work, "helper.sh")
		if err := os.WriteFile(helper, []byte(unixHelper), 0o755); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(dir, "alma")
		newBin := filepath.Join(work, "new-alma")
		envOut := filepath.Join(dir, "env.txt")
		if err := os.WriteFile(target, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		makeFakeApp(t, newBin, envOut)

		pid, stopDummy := spawnDummyPID(t)
		cmd := exec.Command("/bin/sh", helper, strconv.Itoa(pid), target, newBin, work, target)
		cmd.Env = baseEnv()
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		stopDummy()
		if err := cmd.Wait(); err != nil {
			t.Fatalf("unixHelper failed: %v", err)
		}
		assertCompositorEnv(t, parseEnvFile(t, envOut))
	})
}
