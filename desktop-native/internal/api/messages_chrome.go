package api

import (
	"context"
	"time"
)

// MsgSnippet is the snippet reference POST /api/refs/snippets made.
type MsgSnippet struct {
	ID    string `json:"id"`
	URI   string `json:"uri"`
	Title string `json:"title"`
}

// MsgCreateSnippet saves selected message text as a snippet reference
// (createSnippetReference): title empty sends null.
func (c *Client) MsgCreateSnippet(ctx context.Context, threadID, messageID, text, title string) (MsgSnippet, error) {
	body := map[string]any{"threadId": threadID, "messageId": messageID, "text": text, "title": nil}
	if title != "" {
		body["title"] = title
	}
	if messageID == "" {
		body["messageId"] = nil // w5: messageId null, as the @ page sends it
	}
	var out MsgSnippet
	err := c.do(ctx, "POST", "/api/refs/snippets", body, &out)
	return out, err
}

// MsgTranslateSegments is translateSegments: POST /api/refs/translate
// renders each segment in the target language, a name as "Japanese", in
// one call of up to a minute.
func (c *Client) MsgTranslateSegments(ctx context.Context, segments []string, target string) ([]string, error) {
	tctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	var out struct {
		Translations []string `json:"translations"`
	}
	if err := c.do(tctx, "POST", "/api/refs/translate", map[string]any{"segments": segments, "target": target}, &out); err != nil {
		return nil, err
	}
	return out.Translations, nil
}

// LiveTranslation is what POST /api/translate/live answers: one entry per
// segment, "" where it could not be had, and how many came from the
// server's cache.
type LiveTranslation struct {
	Translations []*string `json:"translations"`
	Hits         int       `json:"hits"`
	Model        string    `json:"model"`
}

// LiveTranslate translates finished blocks of an agent's reply into the
// live-translation target (settings liveTranslation), from the server's
// cache when it has them.
func (c *Client) LiveTranslate(ctx context.Context, segments []string) (LiveTranslation, error) {
	var out LiveTranslation
	err := c.do(ctx, "POST", "/api/translate/live", map[string]any{"segments": segments}, &out)
	return out, err
}
