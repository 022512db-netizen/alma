package herdr

import (
	"math"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/macproc"
	"golang.org/x/sys/unix"
)

// The kernel's list is ps's: the same processes, parents, starts and (this
// user's) command lines.
func TestNativeProcessesAsPs(t *testing.T) {
	quoted := exec.Command("/bin/sh", "-c", "sleep 30; :", "a word", "", "two\n\tlines\x7f\x01\x1b[0m\r", "--resume=x", "")
	if err := quoted.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { quoted.Process.Kill(); quoted.Wait() }()
	over := exec.Command("/usr/bin/true")
	if err := over.Start(); err != nil {
		t.Fatal(err)
	}
	defer over.Wait()
	time.Sleep(300 * time.Millisecond)

	now := float64(time.Now().UnixMilli())
	ps, err := psProcesses(now)
	if err != nil {
		t.Fatal(err)
	}
	native, ok := nativeProcesses()
	if !ok {
		t.Fatal("no native list")
	}
	mine := map[int]bool{}
	kernel, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range kernel {
		mine[int(k.Proc.P_pid)] = k.Eproc.Ucred.Uid == uint32(os.Getuid()) && k.Proc.P_stat != 5
	}
	both, same := 0, 0
	for _, pid := range ps.Order {
		want := ps.By[pid]
		got, ok := native.At(pid)
		if !ok {
			continue // over since ps looked
		}
		both++
		if got.PPID != want.PPID {
			t.Errorf("%d: parent %d, ps %d", pid, got.PPID, want.PPID)
		}
		if math.Abs(got.Start-want.Start) > 2_500 {
			t.Errorf("%d: started %v, ps %v", pid, got.Start, want.Start)
		}
		if got.Command == want.Command {
			same++
		} else if mine[pid] && ascii(want.Command) && ascii(got.Command) {
			t.Logf("%d: %.160q, ps %.160q", pid, got.Command, want.Command)
		}
	}
	if both < len(ps.Order)*9/10 {
		t.Errorf("%d of ps's %d", both, len(ps.Order))
	}
	t.Logf("%d in both, %d with the same command line", both, same)
	for _, pid := range []int{os.Getpid(), quoted.Process.Pid, over.Process.Pid} {
		want := ps.By[pid]
		if got, _ := native.At(pid); strings.TrimSpace(got.Command) != strings.TrimSpace(want.Command) {
			t.Errorf("%d: %q, ps %q", pid, got.Command, want.Command)
		}
	}
	if !sortedInts(native.Order) {
		t.Error("not by pid")
	}
}

func ascii(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return r > '~' }) < 0
}

func sortedInts(v []int) bool {
	for i := 1; i < len(v); i++ {
		if v[i] < v[i-1] {
			return false
		}
	}
	return true
}

func BenchmarkProcessList(b *testing.B) {
	b.Run("ps", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			psProcesses(1e12)
		}
	})
	b.Run("native", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			nativeProcesses()
		}
	})
	b.Run("command", func(b *testing.B) {
		b.ReportAllocs()
		pid := os.Getppid()
		for b.Loop() {
			macproc.Command(pid)
		}
	})
}
