package plugins

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// row is one plugins row (database-sqlite.ts plugins table).
type row struct {
	ID, Name, Version, Description, Author string
	Icon                                   *string
	Source, SourcePath                     string
	InstallURL                             *string
	Manifest                               string
	Enabled                                bool
	Settings, InstalledAt, UpdatedAt       string
}

// stateWrite is upsertPluginState's argument: a nil Icon / InstallURL is
// JS undefined, which drizzle's update leaves out of the SET and its
// insert stores as NULL.
type stateWrite struct {
	ID, Name, Version, Description, Author string
	Icon                                   *string
	Source, SourcePath                     string
	InstallURL                             *string
	Manifest                               string
	Enabled                                bool
	Settings, InstalledAt, UpdatedAt       string
}

type querier interface {
	QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error)
}

func nowISO() string { return time.Now().UTC().Format("2006-01-02T15:04:05.000Z") }

// randomUUID is crypto.randomUUID(): a version 4 UUID.
func randomUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

const rowCols = `id, name, version, description, author, icon, source, source_path, install_url, manifest, enabled, settings, installed_at, updated_at`

func scanRow(sc interface{ Scan(...any) error }) (*row, error) {
	var r row
	var icon, url sql.NullString
	var enabled int64
	if err := sc.Scan(&r.ID, &r.Name, &r.Version, &r.Description, &r.Author, &icon, &r.Source, &r.SourcePath, &url, &r.Manifest, &enabled, &r.Settings, &r.InstalledAt, &r.UpdatedAt); err != nil {
		return nil, err
	}
	if icon.Valid {
		r.Icon = &icon.String
	}
	if url.Valid {
		r.InstallURL = &url.String
	}
	r.Enabled = enabled != 0
	return &r, nil
}

// rows is getAllPluginStates, keyed by id.
func rows(ctx context.Context, q querier) (map[string]*row, error) {
	rs, err := q.QueryContext(ctx, `SELECT `+rowCols+` FROM plugins`)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	out := map[string]*row{}
	for rs.Next() {
		r, err := scanRow(rs)
		if err != nil {
			return nil, err
		}
		out[r.ID] = r
	}
	return out, rs.Err()
}

func getRow(ctx context.Context, q querier, id string) (*row, error) {
	r, err := scanRow(q.QueryRowContext(ctx, `SELECT `+rowCols+` FROM plugins WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return r, err
}

// upsertState is databaseService.upsertPluginState.
func upsertState(ctx context.Context, q querier, s stateWrite) error {
	var one int
	err := q.QueryRowContext(ctx, `SELECT 1 FROM plugins WHERE id = ?`, s.ID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		_, err = q.ExecContext(ctx, `INSERT INTO plugins (`+rowCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			s.ID, s.Name, s.Version, s.Description, s.Author, nullable(s.Icon), s.Source, s.SourcePath, nullable(s.InstallURL), s.Manifest, boolInt(s.Enabled), s.Settings, s.InstalledAt, s.UpdatedAt)
		return err
	}
	if err != nil {
		return err
	}
	set := `name = ?, version = ?, description = ?, author = ?`
	args := []any{s.Name, s.Version, s.Description, s.Author}
	if s.Icon != nil {
		set += `, icon = ?`
		args = append(args, *s.Icon)
	}
	set += `, source = ?, source_path = ?`
	args = append(args, s.Source, s.SourcePath)
	if s.InstallURL != nil {
		set += `, install_url = ?`
		args = append(args, *s.InstallURL)
	}
	set += `, manifest = ?, enabled = ?, settings = ?, updated_at = ?`
	args = append(args, s.Manifest, boolInt(s.Enabled), s.Settings, s.UpdatedAt, s.ID)
	_, err = q.ExecContext(ctx, `UPDATE plugins SET `+set+` WHERE id = ?`, args...)
	return err
}

func nullable(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}

// upsertPermission is databaseService.upsertPluginPermission; a nil
// grantedAt (undefined) keeps the stored granted_at on update.
func upsertPermission(ctx context.Context, q querier, pluginID, permission, status string, grantedAt *string) error {
	now := nowISO()
	var id string
	err := q.QueryRowContext(ctx, `SELECT id FROM plugin_permissions WHERE plugin_id = ? AND permission = ?`, pluginID, permission).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		_, err = q.ExecContext(ctx, `INSERT INTO plugin_permissions (id, plugin_id, permission, status, granted_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			randomUUID(), pluginID, permission, status, nullable(grantedAt), now, now)
		return err
	}
	if err != nil {
		return err
	}
	if grantedAt != nil {
		_, err = q.ExecContext(ctx, `UPDATE plugin_permissions SET status = ?, granted_at = ?, updated_at = ? WHERE id = ?`, status, *grantedAt, now, id)
	} else {
		_, err = q.ExecContext(ctx, `UPDATE plugin_permissions SET status = ?, updated_at = ? WHERE id = ?`, status, now, id)
	}
	return err
}

// permissionNames lists a plugin's stored permissions.
func permissionNames(ctx context.Context, q querier, pluginID string) (map[string]bool, error) {
	rs, err := q.QueryContext(ctx, `SELECT permission FROM plugin_permissions WHERE plugin_id = ?`, pluginID)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	out := map[string]bool{}
	for rs.Next() {
		var p string
		if err := rs.Scan(&p); err != nil {
			return nil, err
		}
		out[p] = true
	}
	return out, rs.Err()
}

// deleteState is deletePluginState: the row and, as foreign_keys is on
// in Node's connection (ON DELETE CASCADE), its permissions, in one
// transaction whatever this connection's pragma says.
func deleteState(ctx context.Context, db *sql.DB, id string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM plugin_permissions WHERE plugin_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM plugins WHERE id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}
