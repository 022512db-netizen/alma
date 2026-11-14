package mobilepush

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
)

// rowID is mobile-push.ts rowId: the id a paired phone has in Settings.
func rowID(d device) string {
	key := "t:" + d.token
	if truthy(d.deviceID) {
		key = "d:" + *d.deviceID
	}
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])[:16]
}

func truthy(p *string) bool { return p != nil && *p != "" }

// RevokePhone is revokePairedPhone's transaction (revokeNow inside
// mobilePushTransaction): the phone's whole duplicate group is deleted and
// remembered as revoked. Node's cache of the revoked list must be dropped
// afterwards. A push service that is not ready, or any DB failure, is
// errDefer, before anything is written.
func (s *Service) RevokePhone(ctx context.Context, id string) (removed, revocable bool, err error) {
	db, _, err := s.ready(ctx)
	if err != nil {
		return false, false, err
	}
	tx, err := db.BeginTx(ctx, nil) // _txlock=immediate
	if err != nil {
		return false, false, errDefer
	}
	defer tx.Rollback() //nolint:errcheck
	all, err := devices(ctx, tx)
	if err != nil {
		return false, false, errDefer
	}
	var target *device
	for i := range all {
		if rowID(all[i]) == id {
			target = &all[i]
			break
		}
	}
	if target == nil {
		return false, false, nil
	}
	now := s.now()
	for _, d := range all {
		var in bool
		if truthy(target.deviceID) {
			in = eq(d.deviceID, target.deviceID)
		} else {
			in = !truthy(d.deviceID) && (d.token == target.token || (target.deviceName != nil && eq(d.deviceName, target.deviceName)))
		}
		if !in {
			continue
		}
		key := "token:" + d.token
		if truthy(d.deviceID) {
			key = "device:" + *d.deviceID
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO mobile_revoked_devices (key, device_name, revoked_at) VALUES (?, ?, ?)`, key, strOrNull(d.deviceName), now); err != nil {
			return false, false, errDefer
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM mobile_push_devices WHERE token = ?`, d.token); err != nil {
			return false, false, errDefer
		}
	}
	if err := tx.Commit(); err != nil {
		return false, false, errDefer
	}
	return true, truthy(target.deviceID), nil
}
