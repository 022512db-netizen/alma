package afterturn

// Suggestions back off when they aren't wanted (Discord: Zedric — "老是弹出来
// 要给我创建技能"). A chat whose suggestion was dismissed is not looked at
// again, and every dismissal in a row makes the next suggestion, in any chat,
// wait longer. Creating one starts over. Skills saved by themselves
// (skillExtraction.autoSave) ask nothing, so nothing holds them back.

import (
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"time"
)

// skillQuietDays is how long no skill is suggested after the first, second,
// … dismissal in a row; the last one goes for every further one.
var skillQuietDays = []int{1, 3, 7, 14, 30}

// skillAnswers is the state file: the dismissals since a skill was last
// created, and when the latest was.
type skillAnswers struct {
	Dismissed int       `json:"dismissed"`
	At        time.Time `json:"at"`
}

// until is when a skill may be suggested again.
func (a skillAnswers) until() time.Time {
	if a.Dismissed <= 0 {
		return time.Time{}
	}
	return a.At.AddDate(0, 0, skillQuietDays[min(a.Dismissed, len(skillQuietDays))-1])
}

func (s *Service) skillAnswersRead() (a skillAnswers) {
	if s.SkillAnswersFile == "" {
		return a
	}
	b, err := os.ReadFile(s.SkillAnswersFile)
	if err != nil || json.Unmarshal(b, &a) != nil {
		return skillAnswers{}
	}
	return a
}

// skillAnswered notes how a suggestion was answered.
func (s *Service) skillAnswered(accepted bool, now time.Time) {
	if s.SkillAnswersFile == "" {
		return
	}
	s.answersMu.Lock()
	defer s.answersMu.Unlock()
	a := s.skillAnswersRead()
	if accepted {
		if a.Dismissed == 0 {
			return
		}
		a = skillAnswers{At: now}
	} else {
		a = skillAnswers{Dismissed: a.Dismissed + 1, At: now}
	}
	b, err := json.Marshal(a)
	if err == nil {
		tmp := s.SkillAnswersFile + ".tmp"
		if err = os.MkdirAll(filepath.Dir(tmp), 0o755); err == nil {
			if err = os.WriteFile(tmp, b, 0o600); err == nil {
				err = os.Rename(tmp, s.SkillAnswersFile)
			}
		}
	}
	if err != nil {
		log.Printf("[SkillExtraction] the answer was not kept: %v", err)
	}
}

// skillQuiet: no skill is to be suggested in this chat now.
func (s *Service) skillQuiet(ctx context.Context, db *sql.DB, threadID string, now time.Time) bool {
	if db == nil || skillAutoSave(db) {
		return false
	}
	if t := s.skillAnswersRead().until(); now.Before(t) {
		log.Printf("[SkillExtraction] Skipping - the last suggestion was dismissed, none until %s", t.Local().Format("2006-01-02 15:04"))
		return true
	}
	var declined bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM "chat_messages" WHERE "thread_id" = ? AND
		CASE WHEN json_valid("metadata") THEN json_extract("metadata", '$.extractedSkill.dismissed') END = 1)`, threadID).Scan(&declined)
	if err == nil && declined {
		log.Print("[SkillExtraction] Skipping - a suggestion was dismissed in this chat")
		return true
	}
	return false
}
