package afterturn

// A suggested skill (skillExtraction.autoSave off): extraction leaves
// metadata.extractedSkill = {suggested, name, description, content,
// existingPath, action} on the message, and its card asks. Create saves it
// as the automatic path would (saveExtractedSkill) and the metadata becomes
// the saved skill; Dismiss marks it dismissed, so no device shows it again.

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// SuggestGroup is the route group of POST /api/skill-suggestions/:id.
const SuggestGroup = "skill-suggestions"

// Register adds POST /api/skill-suggestions/:id {accept: bool}, :id the
// message's id.
func (s *Service) Register(r *router.Registry) {
	r.Handle(http.MethodPost, "/api/skill-suggestions/:id", SuggestGroup, true, s.suggestion)
}

func (s *Service) suggestion(w http.ResponseWriter, r *http.Request, raw []byte, over bool) error {
	db := s.DB()
	if db == nil || s.Skills == nil || s.Write == nil {
		httpx.Error(w, r, 503, "Skills are not ready")
		return nil
	}
	b, ok := httpx.JSONBody(r, raw, over)
	if !ok {
		httpx.Error(w, r, 400, "Invalid body")
		return nil
	}
	id := router.Param(r, "id")
	ctx := r.Context()
	var threadID string
	var metaText sql.NullString
	err := db.QueryRowContext(ctx, `SELECT "thread_id", "metadata" FROM "chat_messages" WHERE "id" = ? LIMIT 1`, id).Scan(&threadID, &metaText)
	if errors.Is(err, sql.ErrNoRows) {
		httpx.Error(w, r, 404, "Message not found")
		return nil
	}
	if err != nil {
		return err
	}
	var sug *jsonx.Object
	if metaText.Valid {
		if v, err := jsonx.Parse([]byte(metaText.String)); err == nil {
			if meta, ok := jsonx.AsObject(v); ok {
				sug, _ = jsonx.AsObject(meta.Val("extractedSkill"))
			}
		}
	}
	if sug == nil {
		// A row that never got the suggestion (its write was lost) takes the
		// one the card shows, sent with the answer; a row whose suggestion
		// was already answered keeps its 409.
		sug = cardSuggestion(b)
	}
	if sug == nil || sug.Val("suggested") != true {
		httpx.Error(w, r, 409, "No skill suggestion on this message")
		return nil
	}
	progress := func(stage, message string, extracted *jsonx.Object) {
		if s.Broadcast == nil {
			return
		}
		data := jsonx.NewObject()
		data.Set("threadId", threadID)
		data.Set("messageId", id)
		data.Set("stage", stage)
		data.Set("message", message)
		if extracted != nil {
			data.Set("extractedSkill", extracted)
		}
		_ = s.Broadcast(ctx, "skill_extraction_progress", data)
	}
	patch := jsonx.NewObject()
	if b.Val("accept") != true {
		d := sug.Clone()
		d.Set("suggested", false)
		d.Set("dismissed", true)
		d.Set("dismissedAt", time.Now().UTC().Format("2006-01-02T15:04:05.000Z"))
		patch.Set("extractedSkill", d)
		s.store(ctx, id, patch)
		s.skillAnswered(false, time.Now())
		progress("skipped", "Skill suggestion dismissed", nil)
		httpx.JSON(w, r, 200, map[string]any{"dismissed": true})
		return nil
	}
	analysis := jsonx.NewObject()
	analysis.Set("skillName", sug.Val("name"))
	content, _ := sug.Val("content").(string)
	existing, _ := sug.Val("existingPath").(string)
	extracted := s.saveExtractedSkill(ctx, analysis, content, existing, threadSkillsWorkspace(ctx, db, threadID), progress)
	if extracted == nil {
		httpx.Error(w, r, 500, "Could not save the skill")
		return nil
	}
	patch.Set("extractedSkill", extracted.Clone())
	s.store(ctx, id, patch)
	s.skillAnswered(true, time.Now())
	s.Skills.BroadcastRefreshed()
	httpx.JSON(w, r, 200, extracted)
	return nil
}

// store is Write, or Go's quiet write where Write hands the row to Node
// (an image or file part) and Node is not there: the card's answer must
// reach the row, or the next Create finds the old state.
func (s *Service) store(ctx context.Context, id string, patch *jsonx.Object) {
	if ok, err := s.Write(ctx, id, patch); err == nil && ok {
		return
	}
	s.storeQuiet(ctx, id, patch)
}

// cardSuggestion is the body's suggestion {suggested, name, content,
// existingPath, …}, the card's copy, when it is a usable one.
func cardSuggestion(b *jsonx.Object) *jsonx.Object {
	o, ok := jsonx.AsObject(b.Val("suggestion"))
	if !ok || o.Val("suggested") != true {
		return nil
	}
	if name, _ := o.Val("name").(string); name == "" {
		return nil
	}
	if content, _ := o.Val("content").(string); content == "" {
		return nil
	}
	o = o.Clone()
	// Only the row's own suggestion may update a skill in place: the
	// card's copy is saved as a new one.
	o.Set("existingPath", "")
	o.Set("action", "created")
	return o
}
