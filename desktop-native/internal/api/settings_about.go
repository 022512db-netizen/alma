package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// The zero-permission support assistant (electron/support/support-api.ts),
// which SupportDialog talks to.

// SupportFlag is a DefenseFlag: a rule the local defense matched.
type SupportFlag struct {
	Severity string `json:"severity"` // "warn" or "terminate"
	Rule     string `json:"rule"`
	Reason   string `json:"reason"`
}

// SupportEvent is one `data:` event of a support reply's stream: mode,
// delta, flags (and outbound_flags), done or error, after a local start.
type SupportEvent struct {
	Type       string        `json:"type"`
	Text       string        `json:"text,omitempty"`
	Flags      []SupportFlag `json:"flags,omitempty"`
	Terminated *string       `json:"terminated,omitempty"`
	Message    string        `json:"message,omitempty"`
	Reason     string        `json:"reason,omitempty"`
}

// SupportBlocked is the 422 a message the outbound defense blocks gets.
type SupportBlocked struct {
	Flags []SupportFlag
}

func (e *SupportBlocked) Error() string { return "blocked_by_defense" }

// SupportCreateSession is POST /api/support/session.
func (c *Client) SupportCreateSession(ctx context.Context) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	if err := c.do(ctx, http.MethodPost, "/api/support/session", nil, &out); err != nil {
		return "", err
	}
	return out.ID, nil
}

// SupportDeleteSession is DELETE /api/support/session/:id.
func (c *Client) SupportDeleteSession(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/support/session/"+url.PathEscape(id), nil, nil)
}

// SupportExport is GET /api/support/exports/:kind (version, errors, tasks,
// rearview): the evidence text the user previews before sharing it.
func (c *Client) SupportExport(ctx context.Context, kind string) (string, error) {
	var out struct {
		Text string `json:"text"`
	}
	if err := c.do(ctx, http.MethodGet, "/api/support/exports/"+url.PathEscape(kind), nil, &out); err != nil {
		return "", err
	}
	return out.Text, nil
}

// SupportSend is POST /api/support/session/:id/message: it calls fn with
// each event of the streamed reply until the stream ends. A message the
// outbound defense blocks returns *SupportBlocked, and another refusal an
// *Error. The stream outlives the client's timeout, so it has its own
// client, ended by ctx.
func (c *Client) SupportSend(ctx context.Context, id, text string, fn func(SupportEvent)) error {
	body, _ := json.Marshal(map[string]string{"text": text})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Base+"/api/support/session/"+url.PathEscape(id)+"/message", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Transport: c.HTTP.Transport}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnprocessableEntity {
		var b struct {
			Flags []SupportFlag `json:"flags"`
		}
		data, _ := io.ReadAll(resp.Body)
		_ = json.Unmarshal(data, &b)
		return &SupportBlocked{Flags: b.Flags}
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var e struct {
			Error string `json:"error"`
		}
		data, _ := io.ReadAll(resp.Body)
		_ = json.Unmarshal(data, &e)
		if e.Error == "" {
			e.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return &Error{Status: resp.StatusCode, Message: e.Error}
	}
	// "start" is not the server's: it tells the reply's stream opened, as
	// the dialog's empty assistant row does.
	fn(SupportEvent{Type: "start"})
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var ev SupportEvent
		if json.Unmarshal([]byte(line[len("data: "):]), &ev) != nil {
			continue
		}
		fn(ev)
	}
	return sc.Err()
}
