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
	res, err := buildTreeCached(context.Background(), root, showHidden, treeMaxEntries, -1, false)
	return res.nodes, err == nil
}

// TreeAt is buildFileTree(root, rel, {showHiddenFiles, maxDepth}) for a
// local folder (maxDepth -1: every level); err is the read error of
// root/rel itself.
func TreeAt(root, rel string, showHidden bool, maxDepth int) ([]any, error) {
	return buildTreeAt(root, rel, showHidden, treeMaxEntries, maxDepth)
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

// PreviewErr is Preview with the read's error; httpx.ErrDefer for a file
// that is not a regular one.
func PreviewErr(full string, maxBytes int) (*jsonx.Object, error) {
	res, _, err := readPreview(full, full, maxBytes)
	return res, err
}

// RemotePath reports a path that is a remote host's workspace
// (resolveHostIdForPath): the first workspace row with that path.
func RemotePath(ctx context.Context, db *sql.DB, p string) (bool, error) {
	host, err := RemoteHost(ctx, db, p)
	return host != "", err
}

// RemoteHost is resolveHostIdForPath(p): the remote host of the first
// workspace row with that path, "" for a local one.
func RemoteHost(ctx context.Context, db *sql.DB, p string) (string, error) {
	first, err := queryOne(ctx, db, `"path" = ?`, p)
	if err != nil || first == nil {
		return "", err
	}
	return first.RemoteHostID(), nil
}
