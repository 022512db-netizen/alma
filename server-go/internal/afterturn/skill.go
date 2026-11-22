package afterturn

// G5c-4: finalizeTurn's analyzeAndExtractSkill for a Go turn, up to its
// gate: the skillExtraction settings, the incognito check, the thread's
// cumulative tool-call parts (isToolCallPart: 'tool-<name>' and
// 'dynamic-tool', and the legacy 'tool-invocation') and the last analysis'
// count, which a re-analysis must at least double. A turn the gate skips
// only logs, as in Node.
// A turn that passes it is handed to Node's own analyzeAndExtractSkill
// (threads-rt after-turn-node 'skill'), which checks the gate again and
// reads skillsManager's cache — the existing-skills list of the analysis
// prompt and the refresh after a save are that cache's, which Go's skills
// routes keep apart from it.

import (
	"context"
	"database/sql"
	"log"
	"math"
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/toolmodel"
)

// skill runs the gate for a Go turn and hands a passing turn to Node.
func (s *Service) skill(threadID, messageID string) {
	ctx, cancel := background()
	defer cancel()
	pass, why := skillGate(ctx, s.DB(), threadID)
	if pass {
		s.toNode(ctx, StepSkill, threadID, messageID, why)
	}
}

// skillGate is analyzeAndExtractSkill before its analysis: pass true when
// Node runs it (why says so), false when it skipped with Node's log line.
func skillGate(ctx context.Context, db *sql.DB, threadID string) (pass bool, why string) {
	if db == nil {
		return true, "no database"
	}
	enabled, min, ok := skillSettings(db)
	if !ok {
		return true, "settings"
	}
	if !enabled {
		log.Print("[SkillExtraction] Disabled in settings")
		return false, ""
	}
	var incognito sql.NullInt64
	switch err := db.QueryRowContext(ctx, `SELECT "is_incognito" FROM "chat_threads" WHERE "id" = ? LIMIT 1`, threadID).Scan(&incognito); {
	case err == sql.ErrNoRows:
	case err != nil:
		return true, "thread"
	}
	if incognito.Valid && incognito.Int64 != 0 {
		log.Print("[SkillExtraction] Skipping - incognito thread")
		return false, ""
	}
	total, last, ok := skillToolCalls(ctx, db, threadID)
	if !ok {
		return true, "messages"
	}
	if float64(total) < min {
		log.Printf("[SkillExtraction] Skipping - only %d cumulative tool calls (min: %s)", total, jsNum(min))
		return false, ""
	}
	// A re-analysis waits until the thread has at least doubled its tool
	// calls since the last one (and gained min or more).
	if fresh, need := float64(total)-last, math.Max(min, last); last > 0 && fresh < need {
		log.Printf("[SkillExtraction] Skipping - only %s new tool calls since last analysis at %s (need %s)", jsNum(fresh), jsNum(last), jsNum(need))
		return false, ""
	}
	return true, "analysis"
}

// skillSettings is getSkillExtractionSettings: enabled ?? true (as a
// truthiness) and minToolCalls ?? 5; ok false where the comparison would
// not be a number's (Node runs it).
func skillSettings(db *sql.DB) (enabled bool, min float64, ok bool) {
	e, err := toolmodel.Setting(db, "skillExtraction", "enabled")
	if err != nil {
		return false, 0, false
	}
	m, err := toolmodel.Setting(db, "skillExtraction", "minToolCalls")
	if err != nil {
		return false, 0, false
	}
	enabled = e == nil || jsonx.Truthy(e)
	switch x := m.(type) {
	case nil:
		min = 5
	case float64:
		min = x
	default:
		return false, 0, false
	}
	return enabled, min, true
}

// skillToolCalls counts the thread's tool-call parts and the
// largest skillExtractionToolCallCount of an analyzed row; ok false for a
// row Node would read differently or throw on.
func skillToolCalls(ctx context.Context, db *sql.DB, threadID string) (total int, last float64, ok bool) {
	rows, err := db.QueryContext(ctx, `SELECT "message", "metadata" FROM "chat_messages" WHERE "thread_id" = ?`, threadID)
	if err != nil {
		return 0, 0, false
	}
	defer rows.Close()
	for rows.Next() {
		var msgText, metaText sql.NullString
		if err := rows.Scan(&msgText, &metaText); err != nil {
			return 0, 0, false
		}
		if !msgText.Valid {
			return 0, 0, false
		}
		mv, err := jsonx.Parse([]byte(msgText.String))
		if err != nil {
			return 0, 0, false
		}
		msg, isObj := jsonx.AsObject(mv)
		if !isObj {
			return 0, 0, false
		}
		if parts := msg.Val("parts"); jsonx.Truthy(parts) {
			list, isArr := parts.([]any)
			if !isArr {
				return 0, 0, false // for..of over a non-array
			}
			for _, p := range list {
				if isToolCallPart(p) {
					total++
				}
			}
		}
		if !metaText.Valid {
			continue
		}
		v, err := jsonx.Parse([]byte(metaText.String))
		if err != nil {
			return 0, 0, false
		}
		meta, isObj := jsonx.AsObject(v)
		if !isObj {
			if v == nil {
				continue
			}
			return 0, 0, false
		}
		if !jsonx.Truthy(meta.Val("skillExtractionAnalyzed")) {
			continue
		}
		switch c := meta.Val("skillExtractionToolCallCount").(type) {
		case float64:
			if c != 0 && !math.IsNaN(c) {
				last = math.Max(last, c)
			}
		default:
			if jsonx.Truthy(c) {
				return 0, 0, false // Math.max of a non-number
			}
		}
	}
	return total, last, rows.Err() == nil
}

// isToolCallPart is skill-extraction.ts's isToolCallPart: a part whose
// type is a string starting 'tool-' (AI SDK 5's tool-<name>, the legacy
// tool-invocation) or 'dynamic-tool'.
func isToolCallPart(p any) bool {
	po, ok := jsonx.AsObject(p)
	if !ok {
		return false
	}
	t, ok := po.Val("type").(string)
	return ok && (strings.HasPrefix(t, "tool-") || t == "dynamic-tool")
}

// jsNum is String(n) for the numbers the log lines print.
func jsNum(f float64) string {
	if f == math.Trunc(f) && math.Abs(f) < 1e21 {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return strconv.FormatFloat(f, 'g', -1, 64)
}
