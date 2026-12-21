//go:build !darwin

package app

import "time"

// launchVarInit stands in for the process's start where the kernel's is
// not read: when this package's variables were set, before main.
var launchVarInit = time.Now()

func processStart() (time.Time, bool) { return launchVarInit, true }
