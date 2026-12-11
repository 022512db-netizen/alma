//go:build !windows

package fsbrowse

import "io/fs"

func winEntryKind(fs.DirEntry) (dir, link, ok bool) { return false, false, false }
