package api

import (
	"context"
	"fmt"
	"net/url"
)

// A bot is a first-class citizen like the default Alma agent: it has its
// own routines (cron jobs whose payload.botId is the bot) and its own
// memory (MEMORY.md, daily notes and people next to its SOUL.md).

// BotRoutines is GET /api/bots/:idOrSlug/routines: the bot's own cron
// jobs (for the default bot, the jobs with no botId). Creating, editing,
// toggling and running one goes through the /api/cron/jobs calls.
func (c *Client) BotRoutines(ctx context.Context, idOrSlug string) ([]CronJob, error) {
	var out struct {
		Routines []CronJob `json:"routines"`
	}
	if err := c.do(ctx, "GET", "/api/bots/"+url.PathEscape(idOrSlug)+"/routines", nil, &out); err != nil {
		return nil, err
	}
	return out.Routines, nil
}

// BotMemoryNote is one daily note, memory/YYYY-MM-DD.md.
type BotMemoryNote struct {
	Date string `json:"date"`
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// BotMemoryPerson is one profile under people/.
type BotMemoryPerson struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// BotMemory is a bot's memory folder: MEMORY.md's text, its daily notes
// (newest first) and the people it keeps profiles of.
type BotMemory struct {
	Dir        string            `json:"dir"`
	MemoryPath string            `json:"memoryPath"`
	Memory     string            `json:"memory"`
	Notes      []BotMemoryNote   `json:"notes"`
	People     []BotMemoryPerson `json:"people"`
}

// BotMemoryHit is one search result: a line of a memory file
// (source "file") or a stored memory (source "memory").
type BotMemoryHit struct {
	Source  string  `json:"source"`
	Path    string  `json:"path,omitempty"`
	Line    int     `json:"line,omitempty"`
	Text    string  `json:"text,omitempty"`
	ID      string  `json:"id,omitempty"`
	Content string  `json:"content,omitempty"`
	Score   float64 `json:"score,omitempty"`
}

// BotMemory is GET /api/bots/:idOrSlug/memory.
func (c *Client) BotMemory(ctx context.Context, idOrSlug string) (*BotMemory, error) {
	var out BotMemory
	if err := c.do(ctx, "GET", "/api/bots/"+url.PathEscape(idOrSlug)+"/memory", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// PutBotMemory is PUT /api/bots/:idOrSlug/memory: writes MEMORY.md and
// returns the folder as it is now.
func (c *Client) PutBotMemory(ctx context.Context, idOrSlug, content string) (*BotMemory, error) {
	var out BotMemory
	if err := c.do(ctx, "PUT", "/api/bots/"+url.PathEscape(idOrSlug)+"/memory", map[string]any{"content": content}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// BotMemoryNote is GET /api/bots/:idOrSlug/memory/notes/:date, the day's
// note text.
func (c *Client) BotMemoryNote(ctx context.Context, idOrSlug, date string) (string, error) {
	var out struct {
		Content string `json:"content"`
	}
	if err := c.do(ctx, "GET", "/api/bots/"+url.PathEscape(idOrSlug)+"/memory/notes/"+url.PathEscape(date), nil, &out); err != nil {
		return "", err
	}
	return out.Content, nil
}

// BotMemorySearch is GET /api/bots/:idOrSlug/memory/search over the bot's
// own memory only.
func (c *Client) BotMemorySearch(ctx context.Context, idOrSlug, q string, limit int) ([]BotMemoryHit, error) {
	var out struct {
		Results []BotMemoryHit `json:"results"`
	}
	v := url.Values{"q": {q}}
	if limit > 0 {
		v.Set("limit", fmt.Sprint(limit))
	}
	if err := c.do(ctx, "GET", "/api/bots/"+url.PathEscape(idOrSlug)+"/memory/search?"+v.Encode(), nil, &out); err != nil {
		return nil, err
	}
	return out.Results, nil
}
