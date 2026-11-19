package server

import (
	"context"
	"database/sql"
	"log"
	"os"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/refs"
	"github.com/yetone/alma/server-go/internal/threadshttp"
)

// CrystalReadsEnv keeps crystal's 'turns' and 'brief-material' questions
// in Node (go-bridge(crystal) in electron/crystal/goBridge.ts).
const CrystalReadsEnv = "ALMA_NODE_CRYSTAL_READS"

// crystalMaxTurnsPerRun is MAX_TURNS_PER_RUN in electron/crystal/goBridge.ts.
const crystalMaxTurnsPerRun = 3

// crystalReads answers the extractor's and the brief pipeline's thread
// reads from the database: getThreadWithMessages through
// threadshttp.ReadThread, which defers wherever Node's read would write.
// Every defer, and anything Node would answer differently, asks Node.
type crystalReads struct {
	*nodebridge.Client
	DB  func() *sql.DB
	Now func() time.Time
}

// readThread is getThreadWithMessages(id): ok false sends the op to Node.
func (c *crystalReads) readThread(ctx context.Context, id string) (t *jsonx.Object, ok bool) {
	if c.DB == nil || os.Getenv(CrystalReadsEnv) == "1" {
		return nil, false
	}
	db := c.DB()
	if db == nil {
		return nil, false
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, false
	}
	defer tx.Rollback() //nolint:errcheck // read only
	t, err = threadshttp.ReadThread(tx, id)
	if err != nil {
		return nil, false
	}
	return t, true
}

func (c *crystalReads) anchorProcessed(ctx context.Context, id string) (bool, error) {
	var one int
	err := c.DB().QueryRowContext(ctx, `SELECT 1 FROM crystal_processed_anchors WHERE anchor_id = ?`, id).Scan(&one)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return err == nil, err
}

// CrystalTurns is op 'turns': the thread's user rows not yet in
// crystal_processed_anchors; the last three carry their text and day.
func (c *crystalReads) CrystalTurns(ctx context.Context, threadID string) (*nodebridge.CrystalTurns, error) {
	if out, ok := c.crystalTurns(ctx, threadID); ok {
		return out, nil
	}
	if os.Getenv(CrystalReadsEnv) != "1" {
		log.Printf("[GoCrystalReads] turns %s: node", threadID)
	}
	return c.Client.CrystalTurns(ctx, threadID)
}

func (c *crystalReads) crystalTurns(ctx context.Context, threadID string) (*nodebridge.CrystalTurns, bool) {
	t, ok := c.readThread(ctx, threadID)
	if !ok {
		return nil, false
	}
	if t == nil {
		return &nodebridge.CrystalTurns{}, true
	}
	msgs, _ := t.Val("messages").([]any)
	type userRow struct {
		id  string
		msg any
		ts  any
	}
	var unprocessed []userRow
	for _, v := range msgs {
		row, ok := jsonx.AsObject(v)
		if !ok {
			return nil, false
		}
		m := row.Val("message")
		if m == nil {
			return nil, false // row.message.role throws in Node
		}
		mo, isObj := jsonx.AsObject(m)
		if !isObj || mo.Val("role") != "user" {
			continue
		}
		id, ok := row.Val("id").(string)
		if !ok {
			return nil, false
		}
		done, err := c.anchorProcessed(ctx, id)
		if err != nil {
			return nil, false
		}
		if !done {
			unprocessed = append(unprocessed, userRow{id, m, row.Val("timestamp")})
		}
	}
	out := &nodebridge.CrystalTurns{Found: true}
	firstRead := max(len(unprocessed)-crystalMaxTurnsPerRun, 0)
	for i, r := range unprocessed {
		turn := nodebridge.CrystalTurn{ID: r.id}
		if i >= firstRead {
			text, ok := refs.UIMessageText(r.msg)
			if !ok {
				return nil, false
			}
			day, ok := c.day(r.ts)
			if !ok {
				return nil, false
			}
			turn.Read, turn.Text, turn.Day = true, text, day
		}
		out.Rows = append(out.Rows, turn)
	}
	return out, true
}

// day is String(row.timestamp ?? new Date().toISOString()).slice(0, 10);
// ok false where the slice of UTF-16 units is not a byte slice.
func (c *crystalReads) day(ts any) (string, bool) {
	var s string
	switch v := ts.(type) {
	case nil:
		now := time.Now
		if c.Now != nil {
			now = c.Now
		}
		return now().UTC().Format("2006-01-02"), true
	case string:
		s = v
	default:
		return "", false
	}
	n := min(len(s), 10)
	for i := 0; i < n; i++ {
		if s[i] >= 0x80 {
			return "", false
		}
	}
	return s[:n], true
}

// BriefMaterial is op 'brief-material': each user or assistant row's role
// and uiMessageText, in order.
func (c *crystalReads) BriefMaterial(ctx context.Context, threadID string) ([]nodebridge.BriefRow, bool, error) {
	if rows, found, ok := c.briefMaterial(ctx, threadID); ok {
		return rows, found, nil
	}
	if os.Getenv(CrystalReadsEnv) != "1" {
		log.Printf("[GoCrystalReads] brief-material %s: node", threadID)
	}
	return c.Client.BriefMaterial(ctx, threadID)
}

func (c *crystalReads) briefMaterial(ctx context.Context, threadID string) (rows []nodebridge.BriefRow, found, ok bool) {
	t, ok := c.readThread(ctx, threadID)
	if !ok {
		return nil, false, false
	}
	if t == nil {
		return nil, false, true
	}
	msgs, _ := t.Val("messages").([]any)
	rows = []nodebridge.BriefRow{}
	for _, v := range msgs {
		row, ok := jsonx.AsObject(v)
		if !ok {
			return nil, false, false
		}
		mo, isObj := jsonx.AsObject(row.Val("message"))
		if !isObj {
			continue
		}
		role, _ := mo.Val("role").(string)
		if role != "user" && role != "assistant" {
			continue
		}
		text, ok := refs.UIMessageText(mo)
		if !ok {
			return nil, false, false
		}
		rows = append(rows, nodebridge.BriefRow{Role: role, Text: text})
	}
	return rows, true, true
}
