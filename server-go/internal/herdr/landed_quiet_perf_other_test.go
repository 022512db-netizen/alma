//go:build !unix

package herdr

import "time"

func perfCPU() (own, kids time.Duration) { return 0, 0 }
