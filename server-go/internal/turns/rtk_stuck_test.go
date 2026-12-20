package turns

import (
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// A hung `rtk rewrite` had every later Bash call wait on it for good
// (Discord: cgyy): the call goes on without rtk, and rtk stays out for a
// while instead of being asked again each time.
func TestRtkRewriteHungIsLeftOut(t *testing.T) {
	prevRun, prevWait := rtkRewriteRun, rtkRewriteWait
	release := make(chan struct{})
	t.Cleanup(func() {
		close(release)
		rtkRewriteRun, rtkRewriteWait = prevRun, prevWait
		rtkStuckMu.Lock()
		rtkStuckUntil = time.Time{}
		rtkStuckMu.Unlock()
	})
	calls := 0
	rtkRewriteRun = func(string, string) (int, string) {
		calls++
		<-release
		return 0, "rtk never\n"
	}
	rtkRewriteWait = 50 * time.Millisecond
	cfg := &nodebridge.TurnNativeRtk{Prefix: "'/bin/rtk' ", DBPath: "/db", Binary: "/bin/rtk"}

	start := time.Now()
	if got := rtkApplyFull(cfg, "cd s && sed -n '1,2p' f"); got != "cd s && sed -n '1,2p' f" {
		t.Fatalf("got %q", got)
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("waited %v on a hung rtk", d)
	}
	if !rtkStuck() {
		t.Fatal("rtk should be left out after a rewrite that did not answer")
	}
	if got := rtkApplyFull(cfg, "echo ok && date"); got != "echo ok && date" || calls != 1 {
		t.Fatalf("got %q after %d rewrites", got, calls)
	}
	if got := rtkApply(cfg, "git status"); got != "git status" {
		t.Fatalf("prefix while rtk is stuck: %q", got)
	}

	rtkStuckMu.Lock()
	rtkStuckUntil = time.Now().Add(-time.Second)
	rtkStuckMu.Unlock()
	if got := rtkApply(cfg, "git status"); got != "'/bin/rtk' git status" {
		t.Fatalf("prefix after the pause: %q", got)
	}
}
