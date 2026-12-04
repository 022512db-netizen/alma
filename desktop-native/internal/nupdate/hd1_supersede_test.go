package nupdate

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Two updates downloaded before a restart (1.1.0, Later, then 1.2.0):
// only the newer one is staged, and quitting swaps exactly it in
// (Discord: humorce).
func TestSecondDownloadSupersedesFirst(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the swap helper is PowerShell there; covered by the packaged run")
	}
	installDir := t.TempDir()
	target, exe := fakeApp(t, installDir, "1.0.0")
	next1, _ := fakeApp(t, t.TempDir(), "1.1.0")
	next2, _ := fakeApp(t, t.TempDir(), "1.2.0")
	zip1, zip2 := zipDir(t, next1), zipDir(t, next2)
	ff1 := newFakeFeed(t, "1.1.0", Product, zip1, zip1)
	ff2 := newFakeFeed(t, "1.2.0", Product, zip2, zip2)

	app := sleeper(t)
	u := &Updater{Config: testConfig(ff1, target, exe, "1.0.0"), Pid: app.Process.Pid}
	workDirs := func() []string {
		entries, _ := os.ReadDir(installDir)
		var out []string
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), "."+filepath.Base(target)+".update-") {
				out = append(out, e.Name())
			}
		}
		return out
	}
	install := func() {
		t.Helper()
		up, err := u.Check(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if err := up.Install(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
	}

	install()
	if w := workDirs(); len(w) != 1 {
		t.Fatalf("after the first download: %v", w)
	}
	u.Config.URL = ff2.srv.URL + "/feeds/"
	install()
	if w := workDirs(); len(w) != 1 {
		t.Fatalf("after the second download, staged folders %v, want only the newer one", w)
	}
	// Checking again for the version already staged downloads nothing.
	zipName := "/feeds/" + ArtifactName("1.2.0", runtime.GOOS, runtime.GOARCH, "zip")
	hits := ff2.hits[zipName]
	install()
	if ff2.hits[zipName] != hits {
		t.Fatalf("downloaded the staged version again (%d → %d)", hits, ff2.hits[zipName])
	}
	if w := workDirs(); len(w) != 1 {
		t.Fatalf("after checking again: %v", w)
	}

	relaunch := runtime.GOOS != "darwin" // `open` on a fake bundle would hit LaunchServices
	if relaunch {
		must(t, u.MarkRelaunch())
	}
	app.Process.Kill()
	app.Wait()
	deadline := time.Now().Add(15 * time.Second)
	for {
		b, _ := os.ReadFile(versionFile(target))
		if string(b) == "1.2.0" && len(workDirs()) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("installed %q, staged folders left %v", b, workDirs())
		}
		time.Sleep(100 * time.Millisecond)
	}
	if relaunch {
		for {
			if _, err := os.Stat(filepath.Join(installDir, "relaunched")); err == nil {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("not relaunched")
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	// No helper of the first download swaps anything in afterwards.
	time.Sleep(time.Second)
	if b, _ := os.ReadFile(versionFile(target)); string(b) != "1.2.0" {
		t.Fatalf("later swapped to %q", b)
	}
}
