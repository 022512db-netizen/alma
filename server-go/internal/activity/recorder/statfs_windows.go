//go:build windows

package recorder

import (
	"database/sql"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// hasRoomForVacuum: free disk beside the database for a full copy.
func hasRoomForVacuum(db *sql.DB, live int64) bool {
	var seq int
	var name, file sql.NullString
	if err := db.QueryRow(`PRAGMA database_list`).Scan(&seq, &name, &file); err != nil || file.String == "" {
		return false
	}
	dir, err := windows.UTF16PtrFromString(filepath.Dir(file.String))
	if err != nil {
		return false
	}
	var avail uint64
	if err := windows.GetDiskFreeSpaceEx(dir, &avail, nil, nil); err != nil {
		return false
	}
	return float64(avail) > float64(live)*1.2+512*1024*1024
}
