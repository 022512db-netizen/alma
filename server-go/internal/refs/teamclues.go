package refs

// G225: references/teamTimeClues.ts readTeamPostClues in Go. A team
// member's post that addressed me (@name) is read by the tool model, the
// offline grammar without a usable answer, and its rows land in
// team_time_clues, so a membership no longer wakes Node to read it.

import (
	"context"
	"database/sql"
	"errors"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TeamPost is a channel post as readTeamPostClues reads it.
type TeamPost struct {
	ID, ThreadID string
	// SlotID is metadata.slotId, else the post's id.
	SlotID string
	Author string
	Text   string
	// Timestamp is post.timestamp (the anchor; "" when not a string).
	Timestamp string
	// Stamp is post.timestamp as sent, for the clue ids.
	Stamp any
	// Zone is metadata.sentAtTimeZone when a string, else nil.
	Zone any
	// Hash is teamTimeClues.ts sourceHash.
	Hash string
	// Addressed: a person's post naming me.
	Addressed bool
}

func teamStateKey(id string) string { return "team:" + id }

// TeamPostCurrent is teamPostCluesCurrent with the generator registered
// (server.ts always registers it): this version was read by the model.
func TeamPostCurrent(ctx context.Context, db *sql.DB, id, hash string) (bool, error) {
	var stHash, stParser string
	switch err := db.QueryRowContext(ctx, `SELECT source_hash, parser FROM time_clue_index_state WHERE message_id=?`, teamStateKey(id)).Scan(&stHash, &stParser); {
	case errors.Is(err, sql.ErrNoRows):
		return false, nil
	case err != nil:
		return false, err
	}
	return stHash == hash && stParser == "model", nil
}

// IndexTeamPostClues is readTeamPostClues. ErrTimeCluesNode: nothing was
// written, Node reads it.
func IndexTeamPostClues(ctx context.Context, db *sql.DB, small SmallTextFunc, p TeamPost, channelTitle string) (TimeClueResult, error) {
	cur, err := TeamPostCurrent(ctx, db, p.ID, p.Hash)
	if err != nil {
		return TimeClueResult{}, err
	}
	if cur {
		if _, err := db.ExecContext(ctx, `UPDATE team_time_clues SET channel_title=? WHERE message_id=?`, channelTitle, p.ID); err != nil {
			return TimeClueResult{}, err
		}
		var n int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) AS count FROM team_time_clues WHERE message_id=?`, p.ID).Scan(&n); err != nil {
			return TimeClueResult{}, err
		}
		return TimeClueResult{Count: n, Parser: "model"}, nil
	}
	parser := "model"
	var clues []*timeClue
	hasMore := false
	if p.Addressed {
		zoneName, err := clueZone(p.Zone)
		if err != nil {
			return TimeClueResult{}, err
		}
		anchor, err := clueAnchor(p.Timestamp)
		if err != nil {
			return TimeClueResult{}, err
		}
		var ok bool
		clues, hasMore, ok, err = parseWithModel(ctx, small, p.Text, anchor, true, zoneName)
		if err != nil {
			return TimeClueResult{}, err
		}
		if !ok {
			parser = "grammar"
			if clues, hasMore, err = extractTimeClues(p.Text, anchor, true, zoneName); err != nil {
				return TimeClueResult{}, err
			}
		}
	}
	if err := writeTeamClues(ctx, db, p, clues, parser, channelTitle); err != nil {
		return TimeClueResult{}, err
	}
	return TimeClueResult{Count: len(clues), HasMore: hasMore, Parser: parser}, nil
}

// writeTeamClues is readTeamPostClues's transaction: rows this version no
// longer yields go (receipts with them), the rest stay, a renamed channel
// is kept on them, and the read state is remembered.
func writeTeamClues(ctx context.Context, db *sql.DB, p TeamPost, clues []*timeClue, parser, channelTitle string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ids := make([]string, len(clues))
	keep := map[string]bool{}
	for i, c := range clues {
		ids[i] = sha256Hex(jsonx.Marshal([]any{"team", p.ID, p.Stamp, p.Zone, c.object()}))
		keep[ids[i]] = true
	}
	rows, err := tx.QueryContext(ctx, `SELECT id FROM team_time_clues WHERE message_id=?`, p.ID)
	if err != nil {
		return err
	}
	var stale []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		if !keep[id] {
			stale = append(stale, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range stale {
		if _, err := tx.ExecContext(ctx, `DELETE FROM time_clue_seen WHERE clue_id=?`, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM team_time_clues WHERE id=?`, id); err != nil {
			return err
		}
	}
	for i, c := range clues {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO team_time_clues(id,message_id,thread_id,slot_id,channel_title,author,sent_at,time_zone,date,end_date,clue)
             VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
			ids[i], p.ID, p.ThreadID, p.SlotID, channelTitle, p.Author, p.Timestamp, p.Zone, strOrNull(c.date), strOrNull(c.endDate), string(jsonx.Marshal(c.object()))); err != nil {
			return err
		}
	}
	if len(clues) > 0 {
		if _, err := tx.ExecContext(ctx, `UPDATE team_time_clues SET channel_title=? WHERE message_id=?`, channelTitle, p.ID); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO time_clue_index_state(message_id,source_hash,parser) VALUES(?,?,?)`, teamStateKey(p.ID), p.Hash, parser); err != nil {
		return err
	}
	return tx.Commit()
}
