package workspaces

import (
	"context"
	"database/sql"
	"net/url"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// The pieces of the workspace file routes other groups share (herdr's pane
// folder, B62): fileWatcher's buildFileTree and getFileContent, read
// locally.

// DecodeUTF8 is Buffer.toString('utf8').
func DecodeUTF8(b []byte) string { return decodeUTF8(b) }

// Tree is buildFileTree(root) for a local folder; ok=false when the root
// cannot be read.
func Tree(root string, showHidden bool) ([]any, bool) {
	return buildTree(root, showHidden, treeMaxEntries)
}

// MaxBytesParam is a route's maxBytes query value (-1 when unset);
// ok=false for one Go does not reproduce.
func MaxBytesParam(q url.Values) (int, bool) { return maxBytesParam(q) }

// Preview is getFileContent(”, full, {maxBytes}) for an absolute path
// (maxBytes -1 when unset). ok=false when Node's answer would be an error.
func Preview(full string, maxBytes int) (*jsonx.Object, bool) {
	res, _, err := readPreview(full, full, maxBytes)
	return res, err == nil
}

// RemotePath reports a path that is a remote host's workspace
// (resolveHostIdForPath): the first workspace row with that path.
func RemotePath(ctx context.Context, db *sql.DB, p string) (bool, error) {
	first, err := queryOne(ctx, db, `"path" = ?`, p)
	if err != nil {
		return false, err
	}
	return first != nil && first.RemoteHostID() != "", nil
}
