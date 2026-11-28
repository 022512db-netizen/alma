//go:build windows

package recorder

import "os"

var sigterm os.Signal = os.Kill

func signalName(*os.ProcessState) string { return "" }
