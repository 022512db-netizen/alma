package threadshttp

// G174: the personal agent's ackMessage (server.ts): its "got it" reaction
// on a user message that carries none yet (messageReactions.ts
// ackReactions), checked and written in one transaction and broadcast
// (message_updated). ErrCronPostDefer (nothing written): Node writes it.

import (
	"context"
	"database/sql"
	"errors"

	"github.com/yetone/alma/server-go/internal/dbrow"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// ackDefer is ErrCronPostDefer saying why Node writes the ack (G375).
type ackDefer string

func (w ackDefer) Error() string        { return ErrCronPostDefer.Error() + ": " + string(w) }
func (w ackDefer) Is(target error) bool { return target == ErrCronPostDefer }
func (w ackDefer) DeferWhy() string     { return string(w) }

// NoticeAck is the ackMessage lambda: true when the reaction was written.
func (s *Service) NoticeAck(ctx context.Context, messageID, emoji string) (bool, error) {
	if _, ok := validReactionEmoji(emoji); !ok {
		return false, nil
	}
	db, err := s.db()
	if err != nil {
		return false, ackDefer("no database")
	}
	// existing.message?.role: a message's role never changes, so it is read
	// ahead of the write's transaction.
	var raw sql.NullString
	err = db.QueryRowContext(ctx, `SELECT "message" FROM "chat_messages" WHERE "id" = ?`, messageID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, ackDefer("message row read")
	}
	if !raw.Valid {
		return false, ackDefer("message row null")
	}
	m, err := jsonx.Parse([]byte(raw.String))
	if err != nil {
		return false, ackDefer("message not JSON")
	}
	if o, ok := jsonx.AsObject(m); !ok || o.Val("role") != "user" {
		return false, nil
	}
	written, err := s.UpdateMessageMetadataWith(ctx, messageID, func(cur any) (*jsonx.Object, error) {
		var reactions any
		if c, ok := jsonx.AsObject(cur); ok {
			reactions = c.Val("reactions")
		}
		if len(normalizeReactions(reactions)) > 0 {
			return nil, errStampKept // one the user put there stays alone
		}
		r := jsonx.NewObject()
		r.Set("emoji", emoji)
		r.Set("reactedAt", dbrow.Now())
		r.Set("by", "assistant")
		p := jsonx.NewObject()
		p.Set("reactions", []any{r})
		return p, nil
	})
	switch {
	case errors.Is(err, errStampKept):
		return false, nil
	case err != nil:
		return false, ackDefer("reaction write")
	}
	return written, nil
}
