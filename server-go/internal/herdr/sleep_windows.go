package herdr

import (
	"math"
	"os"

	"github.com/yetone/alma/server-go/internal/herdrtranscript"
)

// fileIno: Windows' stat has none here; change time and size stand alone.
func fileIno(os.FileInfo) uint64 { return 0 }

// SleepPidAlive is sleep.ts pidAlive.
func SleepPidAlive(pid float64) bool {
	if pid != math.Trunc(pid) || pid < math.MinInt32 || pid > math.MaxInt32 {
		return false
	}
	return herdrtranscript.PidAlive(int(pid))
}
