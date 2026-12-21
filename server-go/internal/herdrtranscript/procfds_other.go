//go:build !darwin

package herdrtranscript

// lsofOpenFiles: only macOS reads open files here; lsof runs elsewhere.
func lsofOpenFiles(args []string) (string, bool) { return "", false }
