//go:build !unix

package herdr

import "time"

func cpuTime() time.Duration { return 0 }
