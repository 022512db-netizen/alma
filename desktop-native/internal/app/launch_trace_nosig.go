//go:build windows || js

package app

import "time"

func processCPU() time.Duration { return 0 }
