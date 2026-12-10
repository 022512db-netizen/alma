package threadshttp

// G232: a message rollback's files restored in Go while Node is idle
// (snapshots.Rollback, rollbackToSnapshot's port), so rolling back no
// longer wakes Node for threads-rt rollback-files. Node keeps it while it
// is up (a Node turn may be running), for a snapshot index Go might read
// differently, and under ALMA_NODE_ROLLBACK_FILES=1.

import (
	"errors"
	"os"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/snapshots"
)

var errNodeRollback = errors.New("threadshttp: rollback-files left to Node")

// rollbackFilesInGo answers as threads-rt rollback-files does
// ({result} or {thrown}), or errNodeRollback.
func (s *Service) rollbackFilesInGo(snapshotID any, wsPath string) (*jsonx.Object, error) {
	id, ok := snapshotID.(string)
	if !ok || !s.rtIdle() || os.Getenv("ALMA_NODE_ROLLBACK_FILES") == "1" {
		return nil, errNodeRollback
	}
	res, err := snapshots.Get(wsPath).Rollback(id)
	if err != nil {
		return nil, errNodeRollback
	}
	out := jsonx.NewObject()
	out.Set("result", res)
	return out, nil
}
