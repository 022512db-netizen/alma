package threadshttp

// G469: "proxy GET /api/threads/:id/context-usage (path not rebuilt)" and
// the same on /api/refs/recipes said only that the thread's one-time
// activePath migration (treePathMigration) was not made in Go, not why.
// The why now names the case Go leaves to Node.

import (
	"errors"
)

// notRebuiltWhy is why a thread without _activePathRebuilt was left to
// Node's read: nodeGen is a generating thread no Go turn owns.
func notRebuiltWhy(tx dbtx, id string, nodeGen bool) string {
	const why = "path not rebuilt"
	switch {
	case nodeGen:
		return why + ": generating in Node"
	case !PathMigrateEnabled():
		return why + ": migration off"
	}
	all, err := lightRows(tx, id)
	switch {
	case err != nil:
		return why + ": " + deferReasonOf(err, "rows unread")
	case len(all) == 0:
		return why + ": no rows"
	}
	var path []string
	if _, _, err := walkPath(all, path); err != nil {
		return why + ": " + deferReasonOf(err, "walk failed")
	}
	return why
}

// deferReasonOf is a deferWhy's phrase, else fallback.
func deferReasonOf(err error, fallback string) string {
	var d *deferReason
	if errors.As(err, &d) && d.why != "" {
		return d.why
	}
	return fallback
}
