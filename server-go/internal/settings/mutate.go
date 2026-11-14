package settings

import (
	"context"
	"errors"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// Stored returns the stored settings object (nil, no row). httpx.ErrDefer
// when the database is not open or the row is not a JSON object.
func (s *Service) Stored(ctx context.Context) (*jsonx.Object, error) {
	db, err := s.db()
	if err != nil {
		return nil, err
	}
	return readStored(ctx, db)
}

// Mutate is the read-modify-write other groups do on a section of the
// settings row (Node: acquireSettingsLock, getSettings, saveSettings): fn
// changes the stored object (an empty one when there is no row) in place,
// inside one BEGIN IMMEDIATE transaction under the settings lock. An error
// from fn (httpx.ErrDefer included) aborts without writing. It returns
// JSON.parse of the saved text, what Node broadcasts; it does not
// broadcast (see Broadcast) or call the bridge.
func (s *Service) Mutate(ctx context.Context, fn func(settings *jsonx.Object) error) (*jsonx.Object, error) {
	db, err := s.db()
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := db.BeginTx(ctx, nil) // BEGIN IMMEDIATE (store.Open)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	stored, err := readStored(ctx, tx)
	if err != nil {
		return nil, err
	}
	if stored == nil {
		stored = jsonx.NewObject()
	}
	if err := fn(stored); err != nil {
		return nil, err
	}
	text := jsonx.Marshal(stored)
	now := Timestamp(time.Now())
	res, err := tx.ExecContext(ctx, `UPDATE app_settings SET settings_data = ?, updated_at = ? WHERE id = 'default'`, string(text), now)
	if err == nil {
		if n, _ := res.RowsAffected(); n == 0 {
			_, err = tx.ExecContext(ctx, `INSERT INTO app_settings (id, settings_data, created_at, updated_at) VALUES ('default', ?, ?, ?)`, string(text), now, now)
		}
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		return nil, err
	}
	if s.OnWrite != nil {
		s.OnWrite()
	}
	v, _ := jsonx.Parse(text)
	saved, _ := jsonx.AsObject(v)
	return saved, nil
}

// Broadcast is broadcastSettingsSync on /ws/settings.
func (s *Service) Broadcast(typ string, data any) { s.broadcast(typ, data) }

// ManagedAgentProfiles is getManagedAgentsSettings().profiles (B84: the
// reference search's agent kind): the stored agents section, or the
// defaults, through normalizeManagedAgentsSettings.
func (s *Service) ManagedAgentProfiles(ctx context.Context) ([]*jsonx.Object, error) {
	stored, err := s.Stored(ctx)
	if err != nil {
		return nil, err
	}
	var input any = jsonx.NewObject()
	if stored != nil && jsonx.Truthy(stored.Val("agents")) {
		input = stored.Val("agents")
	}
	n, err := normalizeManagedAgents(input)
	if err != nil {
		return nil, err
	}
	list, _ := n.Val("profiles").([]any)
	out := make([]*jsonx.Object, 0, len(list))
	for _, p := range list {
		o, _ := jsonx.AsObject(p)
		if o == nil {
			return nil, errors.New("settings: a managed agent profile is not an object")
		}
		out = append(out, o)
	}
	return out, nil
}
