package activity

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/yetone/alma/server-go/internal/embeddings"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/toolmodel"
)

// B87b: GET /api/activity-recorder/suggestions — the new-chat hero's
// prompt suggestions (server.ts getActivitySuggestions). Go owns the
// 10-minute per-model cache; Node's copy only serves the requests Go defers.

type suggestCache struct {
	mu          sync.Mutex
	set         bool
	suggestions []string
	expiresAt   float64
	modelKey    string
}

const suggestTTL = 10 * 60 * 1000

func (s *Service) suggestions(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	q, err := parseQuery(r)
	if err != nil {
		return err
	}
	force := false
	if v, _ := q.get("force"); v == "1" || v == "true" {
		force = true
	}
	lang, _ := q.get("lang")
	list, err := s.getSuggestions(r.Context(), force, lang)
	if err != nil {
		return err
	}
	out := make([]any, len(list))
	for i, x := range list {
		out[i] = x
	}
	o := jsonx.NewObject()
	o.Set("suggestions", out)
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

func (s *Service) getSuggestions(ctx context.Context, force bool, lang string) ([]string, error) {
	if s == nil || s.State == nil {
		return nil, httpx.DeferBecause("no activity state")
	}
	st, err := s.State(ctx, true)
	if err != nil {
		return nil, httpx.DeferBecause("activity state")
	}
	if st.EnsureError != "" || !st.Store {
		return nil, nil // the try/catch around ensureActivityServices
	}
	db, err := s.db()
	if err != nil {
		return nil, err
	}
	model, err := toolModelString(db)
	if err != nil || model == "" {
		return nil, err
	}
	providerID, modelID, ok := embeddings.ParseModelString(model)
	if !ok {
		return nil, nil
	}
	languageName := suggestionLanguageName(lang)
	if languageName == "" {
		general, err := toolmodel.Setting(db, "general", "language")
		if err != nil {
			return nil, httpx.DeferBecause("language setting")
		}
		languageName = suggestionLanguageName(general)
	}
	key := suggestionsCacheKey(model, languageName)
	now := float64(s.now().UnixMilli())
	c := &s.sugg
	if !force {
		c.mu.Lock()
		hit := c.set && c.modelKey == key && c.expiresAt > now
		cached := c.suggestions
		c.mu.Unlock()
		if hit {
			return cached, nil
		}
	}
	lines, err := suggestionLines(db, now)
	if err != nil || len(lines) == 0 {
		return nil, err
	}
	prompt := "Recent activity (most recent first):\n\n" + strings.Join(lines, "\n") + "\n\nReturn a JSON array of 4-5 suggestion strings."
	text, ok, err := s.toolText(ctx, providerID, modelID, suggestionsSystem(languageName), prompt)
	if errors.Is(err, errDefer) {
		return nil, err
	}
	if !ok && err == nil {
		return nil, nil // getAIModelByProviderId → null
	}
	if err != nil {
		return nil, nil // the catch: [] and nothing cached
	}
	list, ok := parseSuggestions(text)
	if !ok {
		return nil, nil
	}
	c.mu.Lock()
	c.set, c.suggestions, c.expiresAt, c.modelKey = true, list, now+suggestTTL, key
	c.mu.Unlock()
	return list, nil
}

// suggestionLanguageName is activitySuggestionsPrompt.ts
// suggestionLanguageName: the model-facing name of a UI language tag (the
// client's ?lang=, else general.language); "" when unknown, and then the
// suggestions follow the activity log's language.
func suggestionLanguageName(tag any) string {
	str, ok := tag.(string)
	if !ok {
		return ""
	}
	l := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(str)), "_", "-")
	is := func(p string) bool { return l == p || strings.HasPrefix(l, p+"-") }
	switch {
	case is("zh"):
		for _, p := range []string{"zh-hant", "zh-tw", "zh-hk", "zh-mo"} {
			if strings.HasPrefix(l, p) {
				return "Traditional Chinese"
			}
		}
		return "Simplified Chinese"
	case is("ja"):
		return "Japanese"
	case is("ko"):
		return "Korean"
	case is("en"):
		return "English"
	}
	return ""
}

// suggestionsSystem is buildSuggestionsSystemPrompt.
func suggestionsSystem(languageName string) string {
	rule := "- Match the dominant language of the activity content (e.g. if the activity is in Chinese, output Chinese suggestions)."
	if languageName != "" {
		rule = "- Write every suggestion in " + languageName + ", whatever language the activity log is in. Keep project names, file names, identifiers and code verbatim."
	}
	return fmt.Sprintf(suggestionsSystemTmpl, rule)
}

// suggestionsCacheKey is suggestionsCacheKey: a language change regenerates.
func suggestionsCacheKey(model, languageName string) string {
	if languageName == "" {
		return model
	}
	return model + "\n" + languageName
}

// parseSuggestions is the try block after generateText: ok is false where
// JSON.parse throws.
func parseSuggestions(text string) ([]string, bool) {
	cleaned := jsonx.TrimJS(stripFenceEnd(stripFenceStart(jsonx.TrimJS(text))))
	v, err := jsonx.Parse([]byte(cleaned))
	if err != nil {
		return nil, false
	}
	list := []string{}
	arr, isArr := v.([]any)
	if !isArr {
		return list, true
	}
	for _, x := range arr {
		str, ok := x.(string)
		if !ok {
			continue
		}
		str = jsonx.TrimJS(str)
		if n := utf16Len(str); n == 0 || n > 120 {
			continue
		}
		list = append(list, str)
		if len(list) == 5 {
			break
		}
	}
	return list, true
}

// suggestionLines is the sessions → prompt-line mapping.
func suggestionLines(db *sql.DB, now float64) ([]string, error) {
	since := now - 3*24*60*60*1000
	rows, err := listSessions(db, 30, 0, &since, nil, "analyzed")
	if err != nil {
		return nil, err
	}
	if len(rows) > 12 {
		rows = rows[:12]
	}
	var lines []string
	for _, rw := range rows {
		o, err := toSession(rw)
		if err != nil {
			return nil, err
		}
		text := func(k string) (string, error) {
			v := o.Val(k)
			if !jsonx.Truthy(v) {
				return "", nil
			}
			str, ok := v.(string)
			if !ok {
				return "", errDefer // .trim of a non-string
			}
			return jsonx.TrimJS(str), nil
		}
		title, err := text("analysisTitle")
		if err != nil {
			return nil, err
		}
		desc, err := text("analysisDescription")
		if err != nil {
			return nil, err
		}
		project := ""
		if p := o.Val("project"); jsonx.Truthy(p) {
			str, ok := p.(string)
			if !ok {
				return nil, errDefer
			}
			project = "[" + str + "]"
		}
		join := func(k string, n int, sep, prefix, suffix string) (string, error) {
			v := o.Val(k)
			if v == nil {
				return "", nil
			}
			list, ok := strList(v)
			if !ok {
				return "", errDefer
			}
			if len(list) == 0 {
				return "", nil
			}
			if len(list) > n {
				list = list[:n]
			}
			return prefix + strings.Join(list, sep) + suffix, nil
		}
		topics, err := join("topics", 4, ", ", " (", ")")
		if err != nil {
			return nil, err
		}
		highlights, err := join("highlights", 2, "; ", " — ", "")
		if err != nil {
			return nil, err
		}
		if title == "" && desc == "" {
			continue
		}
		line := "- " + project + " " + title + topics + highlights
		if desc != "" {
			d, ok := jsSlice(desc, 240)
			if !ok {
				return nil, errDefer
			}
			line += "\n  " + d
		}
		lines = append(lines, jsonx.TrimJS(line))
	}
	if len(lines) > 10 {
		lines = lines[:10]
	}
	return lines, nil
}
