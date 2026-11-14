package settings

import (
	"errors"
	"net/http"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// RemoteLaunchGroup is POST /api/remote-launch's kill-switch name.
const RemoteLaunchGroup = "remote-launch"

// RemoteLaunch is POST /api/remote-launch: the native shell records
// remoteLaunch's lastWindow/lastHostId/openOnLaunch/clientOnly, which a
// PUT /api/settings keeps (keepServerOwnedRemoteLaunch). Node's
// patchRemoteLaunch writes the row under the settings lock with no
// broadcast and nothing for its caches; without a row it writes nothing.
func (s *Service) RemoteLaunch(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	in, ok := httpx.JSONBody(r, body, over)
	if !ok {
		return errDefer
	}
	db, err := s.db()
	if err != nil {
		return err
	}
	patch := jsonx.NewObject()
	if v, _ := in.Val("lastWindow").(string); v == "remote" || v == "local" {
		patch.Set("lastWindow", v)
	}
	if in.Has("lastHostId") {
		if v, _ := in.Val("lastHostId").(string); v != "" {
			patch.Set("lastHostId", v)
		} else {
			patch.Set("lastHostId", nil)
		}
	}
	if v, _ := in.Val("openOnLaunch").(string); v == "lastRemote" || v == "local" || v == "ask" {
		patch.Set("openOnLaunch", v)
	}
	if v, isBool := in.Val("clientOnly").(bool); isBool {
		patch.Set("clientOnly", v)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	ctx := r.Context()
	tx, err := db.BeginTx(ctx, nil) // BEGIN IMMEDIATE (store.Open)
	if err != nil {
		return errDefer
	}
	defer tx.Rollback()
	data, err := readStored(ctx, tx)
	if err != nil {
		// errDefer for a row that is not a JSON object (Node replaces it
		// with {remoteLaunch}); a read error is Node's 500.
		return errDefer
	}
	if data != nil {
		rl := jsonx.NewObject()
		if cur, ok := jsonx.AsObject(data.Val("remoteLaunch")); ok {
			for _, k := range cur.Keys() {
				rl.Set(k, cur.Val(k))
			}
		}
		for _, k := range patch.Keys() {
			rl.Set(k, patch.Val(k))
		}
		data.Set("remoteLaunch", rl)
		res, err := tx.ExecContext(ctx, `UPDATE app_settings SET settings_data = ?, updated_at = ? WHERE id = 'default'`, string(jsonx.Marshal(data)), Timestamp(time.Now()))
		if err == nil {
			if n, _ := res.RowsAffected(); n != 1 {
				err = errors.New("settings row vanished")
			}
		}
		if err == nil {
			err = tx.Commit()
		}
		if err != nil {
			return errDefer
		}
		if s.OnWrite != nil {
			s.OnWrite()
		}
	}
	out := jsonx.NewObject()
	out.Set("success", true)
	httpx.JSON(w, r, 200, out)
	return nil
}
