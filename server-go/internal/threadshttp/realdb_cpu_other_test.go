//go:build !unix

package threadshttp

import "time"

func processCPU() time.Duration { return 0 }
