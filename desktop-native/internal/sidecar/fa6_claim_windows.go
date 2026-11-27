//go:build windows

package sidecar

// The job object ends the server with the app, so no earlier run's server
// is left to find (fa6_proc_windows.go): what holds the port is attached to
// when it answers, else the server starts on the next free port.
func fa6ListenerPid(port int) int  { return 0 }
func fa6ListenPorts(pid int) []int { return nil }
func fa6Command(pid int) string    { return "" }
func fa6Alive(pid int) bool        { return false }
func fa6Terminate(pid int)         {}
