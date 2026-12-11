package server

import (
	"context"
	"errors"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// herdrRemoteTree is getRemoteDaemon(host).call('tree', {path, showHidden})
// with the daemon's 60 s call timeout, for a pane whose folder is a remote
// host's workspace (G312).
func (s *Server) herdrRemoteTree(ctx context.Context, host, p string, showHidden bool) (any, error) {
	if s.remoteFS == nil {
		return nil, errors.New("Remote daemon is not running")
	}
	raw, err := s.remoteFS.Call(ctx, host, "tree", map[string]any{"path": p, "showHidden": showHidden}, 60*time.Second)
	if err != nil {
		return nil, err
	}
	return jsonx.Parse(raw)
}
