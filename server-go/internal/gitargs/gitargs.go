// Package gitargs holds options the server's own git runs take.
package gitargs

// Index is git's arguments for a run in dir that looks at every file of the
// index (status, add): on a Mac's own disk from one thread. Git's up to 20
// threads wait on one another in the kernel there, two to three times the CPU
// for the same answer. On a network disk each look is a wait of its own, so
// there git keeps its threads.
func Index(dir string, args ...string) []string {
	if !oneThread(dir) {
		return args
	}
	return append([]string{"-c", "core.preloadIndex=false"}, args...)
}
