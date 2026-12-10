package server

// G214 (request build R4b): the old-image offload's threshold for Go's
// history wire, read as prepareTurnRequest reads it (parsedSettings, the
// settings row's JSON; no row: the default).

import (
	"context"
	"database/sql"
	"errors"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/turnprep"
)

// imageOffloadSetting is imageOffloadAt(parsedSettings?.chat?.imageOffloadAt);
// ok is false where the settings row cannot be read.
func imageOffloadSetting(ctx context.Context, db *sql.DB) (int, bool) {
	var raw string
	switch err := db.QueryRowContext(ctx, `SELECT settings_data FROM app_settings WHERE id = 'default'`).Scan(&raw); {
	case errors.Is(err, sql.ErrNoRows):
		return turnprep.ImageOffloadAt(nil), true
	case err != nil:
		return 0, false
	}
	v, err := jsonx.Parse([]byte(raw))
	if err != nil {
		return 0, false
	}
	var setting any
	if o, ok := jsonx.AsObject(v); ok {
		if chat, ok := jsonx.AsObject(o.Val("chat")); ok {
			setting = chat.Val("imageOffloadAt")
		}
	}
	return turnprep.ImageOffloadAt(setting), true
}
