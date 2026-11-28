//go:build !windows

package recorder

import (
	"database/sql"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// hasRoomForVacuum: free disk beside the database for a full copy.
func hasRoomForVacuum(db *sql.DB, live int64) bool {
	var seq int
	var name, file sql.NullString
	if err := db.QueryRow(`PRAGMA database_list`).Scan(&seq, &name, &file); err != nil || file.String == "" {
		return false
	}
	var st unix.Statfs_t
	if err := unix.Statfs(filepath.Dir(file.String), &st); err != nil {
		return false
	}
	return float64(st.Bavail)*float64(st.Bsize) > float64(live)*1.2+512*1024*1024
}
