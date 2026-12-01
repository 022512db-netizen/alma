package crystal

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// The SQL of database-sqlite.ts's crystal* methods, statement for
// statement. Rows are kept as the typed shapes service.ts writes; a stored
// value of another shape (only a hand-edited database has one) is
// errOdd, which a route answers by deferring to Node.

var errOdd = errors.New("crystal: a stored row this port does not reproduce")

// now is new Date().toISOString().
func now() string { return time.Now().UTC().Format("2006-01-02T15:04:05.000Z") }

type querier interface {
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error)
}

// crystalRow is CrystalRow, in the table's (and the object literal's) key order.
type crystalRow struct {
	ID, Origin, Stage, Name string
	Type                    *string
	Dormant                 int64
	Slot                    *int64
	TermID                  *string
	Checklist               string
	Notified                int64
	CreatedAt, UpdatedAt    string
	FormalAt                *string
}

func strOrNull(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}

func intOrNull(p *int64) any {
	if p == nil {
		return nil
	}
	return float64(*p)
}

// object is the row as res.json sends it.
func (c *crystalRow) object() *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("id", c.ID)
	o.Set("origin", c.Origin)
	o.Set("stage", c.Stage)
	o.Set("name", c.Name)
	o.Set("type", strOrNull(c.Type))
	o.Set("dormant", float64(c.Dormant))
	o.Set("slot", intOrNull(c.Slot))
	o.Set("term_id", strOrNull(c.TermID))
	o.Set("checklist", c.Checklist)
	o.Set("notified", float64(c.Notified))
	o.Set("created_at", c.CreatedAt)
	o.Set("updated_at", c.UpdatedAt)
	o.Set("formal_at", strOrNull(c.FormalAt))
	return o
}

const crystalCols = `id, origin, stage, name, type, dormant, slot, term_id, checklist, notified, created_at, updated_at, formal_at`

// scanText reads a TEXT column that must hold text (or NULL when nullable).
func scanText(v any, nullable bool) (*string, error) {
	switch x := v.(type) {
	case nil:
		if nullable {
			return nil, nil
		}
	case string:
		return &x, nil
	case []byte:
		// modernc returns TEXT as string; a BLOB is a Buffer in Node.
	}
	return nil, errOdd
}

func scanInt(v any, nullable bool) (*int64, error) {
	switch x := v.(type) {
	case nil:
		if nullable {
			return nil, nil
		}
	case int64:
		if x > 1<<53 || x < -(1<<53) {
			return nil, errOdd
		}
		return &x, nil
	}
	return nil, errOdd
}

func scanCrystals(rows *sql.Rows) ([]*crystalRow, error) {
	defer rows.Close()
	var out []*crystalRow
	for rows.Next() {
		v := make([]any, 13)
		p := make([]any, 13)
		for i := range v {
			p[i] = &v[i]
		}
		if err := rows.Scan(p...); err != nil {
			return nil, err
		}
		c := &crystalRow{}
		var err error
		texts := []struct {
			i   int
			dst **string
			nul bool
		}{{4, &c.Type, true}, {7, &c.TermID, true}, {12, &c.FormalAt, true}}
		for _, t := range texts {
			if *t.dst, err = scanText(v[t.i], t.nul); err != nil {
				return nil, err
			}
		}
		req := []struct {
			i   int
			dst *string
		}{{0, &c.ID}, {1, &c.Origin}, {2, &c.Stage}, {3, &c.Name}, {8, &c.Checklist}, {10, &c.CreatedAt}, {11, &c.UpdatedAt}}
		for _, t := range req {
			s, err := scanText(v[t.i], false)
			if err != nil {
				return nil, err
			}
			*t.dst = *s
		}
		d, err := scanInt(v[5], false)
		if err != nil {
			return nil, err
		}
		n, err := scanInt(v[9], false)
		if err != nil {
			return nil, err
		}
		if c.Slot, err = scanInt(v[6], true); err != nil {
			return nil, err
		}
		c.Dormant, c.Notified = *d, *n
		out = append(out, c)
	}
	return out, rows.Err()
}

func getCrystal(ctx context.Context, q querier, id string) (*crystalRow, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+crystalCols+` FROM crystals WHERE id = ?`, id)
	if err != nil {
		return nil, err
	}
	list, err := scanCrystals(rows)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return list[0], nil
}

func listCrystals(ctx context.Context, q querier) ([]*crystalRow, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+crystalCols+` FROM crystals ORDER BY updated_at DESC`)
	if err != nil {
		return nil, err
	}
	return scanCrystals(rows)
}

func putCrystal(ctx context.Context, q querier, c *crystalRow) error {
	var slot any
	if c.Slot != nil {
		slot = *c.Slot
	}
	_, err := q.ExecContext(ctx, `INSERT INTO crystals (id, origin, stage, name, type, dormant, slot, term_id, checklist, notified, created_at, updated_at, formal_at)
                 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
                 ON CONFLICT(id) DO UPDATE SET origin=excluded.origin, stage=excluded.stage, name=excluded.name, type=excluded.type, dormant=excluded.dormant, slot=excluded.slot,
                 term_id=excluded.term_id, checklist=excluded.checklist, notified=excluded.notified, updated_at=excluded.updated_at, formal_at=excluded.formal_at`,
		c.ID, c.Origin, c.Stage, c.Name, strOrNull(c.Type), c.Dormant, slot, strOrNull(c.TermID), c.Checklist, c.Notified, c.CreatedAt, c.UpdatedAt, strOrNull(c.FormalAt))
	return err
}

// termRow is CrystalTermRow.
type termRow struct {
	ID, Term, Status                      string
	Count                                 int64
	TurnIDs, ThreadIDs, Days, Occurrences string
	CrystalID                             *string
	CreatedAt, UpdatedAt                  string
}

func getTerm(ctx context.Context, q querier, id string) (*termRow, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, term, status, count, turn_ids, thread_ids, days, occurrences, crystal_id, created_at, updated_at FROM crystal_terms WHERE id = ?`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, rows.Err()
	}
	v := make([]any, 11)
	p := make([]any, 11)
	for i := range v {
		p[i] = &v[i]
	}
	if err := rows.Scan(p...); err != nil {
		return nil, err
	}
	t := &termRow{}
	for i, dst := range []*string{&t.ID, &t.Term, &t.Status, nil, &t.TurnIDs, &t.ThreadIDs, &t.Days, &t.Occurrences, nil, &t.CreatedAt, &t.UpdatedAt} {
		if dst == nil {
			continue
		}
		s, err := scanText(v[i], false)
		if err != nil {
			return nil, err
		}
		*dst = *s
	}
	n, err := scanInt(v[3], false)
	if err != nil {
		return nil, err
	}
	t.Count = *n
	if t.CrystalID, err = scanText(v[8], true); err != nil {
		return nil, err
	}
	return t, nil
}

func putTerm(ctx context.Context, q querier, t *termRow) error {
	_, err := q.ExecContext(ctx, `INSERT INTO crystal_terms (id, term, status, count, turn_ids, thread_ids, days, occurrences, crystal_id, created_at, updated_at)
                 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
                 ON CONFLICT(id) DO UPDATE SET term=excluded.term, status=excluded.status, count=excluded.count, turn_ids=excluded.turn_ids, thread_ids=excluded.thread_ids,
                 days=excluded.days, occurrences=excluded.occurrences, crystal_id=excluded.crystal_id, updated_at=excluded.updated_at`,
		t.ID, t.Term, t.Status, t.Count, t.TurnIDs, t.ThreadIDs, t.Days, t.Occurrences, strOrNull(t.CrystalID), t.CreatedAt, t.UpdatedAt)
	return err
}

// countContours is crystalListTerms('contour').length.
func countContours(ctx context.Context, q querier) (int, error) {
	rows, err := q.QueryContext(ctx, `SELECT COUNT(*) FROM crystal_terms WHERE status = ?`, "contour")
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	n := 0
	if rows.Next() {
		if err := rows.Scan(&n); err != nil {
			return 0, err
		}
	}
	return n, rows.Err()
}

// addMaterial is crystalAddMaterial: INSERT OR IGNORE, true when a row went in.
func addMaterial(ctx context.Context, q querier, crystalID, kind, ref, source string) (bool, error) {
	res, err := q.ExecContext(ctx, `INSERT OR IGNORE INTO crystal_materials (crystal_id, kind, ref, source, created_at) VALUES (?, ?, ?, ?, ?)`,
		crystalID, kind, ref, source, now())
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// removeMaterial is crystalRemoveMaterial.
func removeMaterial(ctx context.Context, q querier, crystalID string, id int64) (bool, error) {
	res, err := q.ExecContext(ctx, `DELETE FROM crystal_materials WHERE crystal_id = ? AND id = ?`, crystalID, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// materialRow is CrystalMaterialRow.
type materialRow struct {
	ID                                      int64
	CrystalID, Kind, Ref, Source, CreatedAt string
}

func listMaterials(ctx context.Context, q querier, crystalID string) ([]materialRow, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, crystal_id, kind, ref, source, created_at FROM crystal_materials WHERE crystal_id = ? ORDER BY created_at ASC`, crystalID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []materialRow
	for rows.Next() {
		v := make([]any, 6)
		p := make([]any, 6)
		for i := range v {
			p[i] = &v[i]
		}
		if err := rows.Scan(p...); err != nil {
			return nil, err
		}
		m := materialRow{}
		id, err := scanInt(v[0], false)
		if err != nil {
			return nil, err
		}
		m.ID = *id
		for i, dst := range []*string{&m.CrystalID, &m.Kind, &m.Ref, &m.Source, &m.CreatedAt} {
			s, err := scanText(v[i+1], false)
			if err != nil {
				return nil, err
			}
			*dst = *s
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func anchorProcessed(ctx context.Context, q querier, anchorID string) (bool, error) {
	rows, err := q.QueryContext(ctx, `SELECT 1 FROM crystal_processed_anchors WHERE anchor_id = ?`, anchorID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	return rows.Next(), rows.Err()
}

func markAnchorProcessed(ctx context.Context, q querier, anchorID string) error {
	_, err := q.ExecContext(ctx, `INSERT OR IGNORE INTO crystal_processed_anchors (anchor_id, processed_at) VALUES (?, ?)`, anchorID, now())
	return err
}

func insertBundle(ctx context.Context, q querier, id string, name *string, threadID, anchorIDs, createdAt string) error {
	_, err := q.ExecContext(ctx, `INSERT INTO crystal_bundles (id, name, thread_id, anchor_ids, created_at) VALUES (?, ?, ?, ?, ?)`,
		id, strOrNull(name), threadID, anchorIDs, createdAt)
	return err
}

// getMessageText is the prefill's read of getMessageById(anchorId): the
// message's text parts joined with ' ' (a non-text part adds the empty string). ok=false
// when the stored message is a shape this port does not read the same way.
// getMessageTime is a stored message's timestamp, "" when it is gone.
func getMessageTime(ctx context.Context, q querier, id string) string {
	rows, err := q.QueryContext(ctx, `SELECT timestamp FROM chat_messages WHERE id = ?`, id)
	if err != nil {
		return ""
	}
	defer rows.Close()
	var ts sql.NullString
	if !rows.Next() || rows.Scan(&ts) != nil {
		return ""
	}
	return ts.String
}

func getMessageText(ctx context.Context, q querier, id string) (text string, found, ok bool) {
	rows, err := q.QueryContext(ctx, `SELECT message FROM chat_messages WHERE id = ?`, id)
	if err != nil {
		return "", false, false
	}
	defer rows.Close()
	if !rows.Next() {
		return "", false, rows.Err() == nil
	}
	var raw any
	if err := rows.Scan(&raw); err != nil {
		return "", false, false
	}
	s, isStr := raw.(string)
	if !isStr {
		return "", false, false
	}
	v, err := jsonx.Parse([]byte(s))
	if err != nil {
		return "", false, false
	}
	m, isObj := jsonx.AsObject(v)
	if !isObj {
		return "", false, false
	}
	parts := m.Val("parts")
	if parts == nil {
		return "", true, true
	}
	list, isArr := parts.([]any)
	if !isArr {
		return "", false, false
	}
	out := make([]string, len(list))
	for i, p := range list {
		po, isObj := jsonx.AsObject(p)
		if !isObj {
			if p == nil {
				return "", false, false // (p as {type}).type of null throws
			}
			continue // a primitive's .type is undefined → ''
		}
		if po.Val("type") != "text" {
			continue
		}
		switch t := po.Val("text").(type) {
		case nil: // undefined and null both join as ''
		case string:
			out[i] = t
		default:
			return "", false, false
		}
	}
	return joinStrings(out, " "), true, true
}

func joinStrings(s []string, sep string) string {
	n := 0
	for _, x := range s {
		n += len(x) + len(sep)
	}
	b := make([]byte, 0, n)
	for i, x := range s {
		if i > 0 {
			b = append(b, sep...)
		}
		b = append(b, x...)
	}
	return string(b)
}
