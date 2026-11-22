package schema

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
)

// Dump is the schema golden: sqlite_master (sorted, SQL whitespace
// collapsed, no rootpage), PRAGMA table_info of every table, auto_vacuum,
// and the markers a migration run leaves (migrations names, fts_metadata,
// gallery_cache_meta schema_version) without their timestamps.
func Dump(ctx context.Context, db *sql.DB) (string, error) {
	var b strings.Builder
	q := func(query string, f func(vals []sql.NullString)) error {
		rows, err := db.QueryContext(ctx, query)
		if err != nil {
			return err
		}
		defer rows.Close()
		cols, _ := rows.Columns()
		for rows.Next() {
			vals := make([]sql.NullString, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				return err
			}
			f(vals)
		}
		return rows.Err()
	}
	var tables []string
	if err := q(`SELECT type, name, tbl_name, sql FROM sqlite_master ORDER BY type, name`, func(v []sql.NullString) {
		fmt.Fprintf(&b, "%s|%s|%s|%s\n", v[0].String, v[1].String, v[2].String, strings.Join(strings.Fields(v[3].String), " "))
		if v[0].String == "table" {
			tables = append(tables, v[1].String)
		}
	}); err != nil {
		return "", err
	}
	sort.Strings(tables)
	for _, t := range tables {
		fmt.Fprintf(&b, "table_info %s\n", t)
		if err := q("PRAGMA table_info('"+strings.ReplaceAll(t, "'", "''")+"')", func(v []sql.NullString) {
			dflt := "NULL"
			if v[4].Valid {
				dflt = v[4].String
			}
			fmt.Fprintf(&b, "  %s %s %s notnull=%s dflt=%s pk=%s\n", v[0].String, v[1].String, v[2].String, v[3].String, dflt, v[5].String)
		}); err != nil {
			return "", err
		}
	}
	if err := q(`PRAGMA auto_vacuum`, func(v []sql.NullString) { fmt.Fprintf(&b, "auto_vacuum %s\n", v[0].String) }); err != nil {
		return "", err
	}
	marker := func(label, query string) {
		_ = q(query, func(v []sql.NullString) { fmt.Fprintf(&b, "%s %s\n", label, v[0].String) })
	}
	marker("migration", `SELECT name FROM migrations ORDER BY name`)
	marker("fts_metadata", `SELECT key || '=' || value FROM fts_metadata ORDER BY key`)
	marker("provider", `SELECT id || '|' || coalesce(base_url, '') FROM providers ORDER BY id`)
	marker("gallery_cache_meta", `SELECT key || '=' || value FROM gallery_cache_meta WHERE key = 'schema_version'`)
	return b.String(), nil
}
