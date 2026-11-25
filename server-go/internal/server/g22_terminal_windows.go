package server

// isExecFile: the Windows spec is Node's (termSpecIdle defers there).
func isExecFile(string) bool { return false }
