package api

import (
	"context"
	"encoding/json"
	"net/url"
)

// CVWorkspace is GET /api/workspaces/:id, as far as the title strip's
// thread meta reads it (ChatLayout's workspace fetch).
type CVWorkspace struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Path         string  `json:"path"`
	RemoteHostID *string `json:"remoteHostId"`
	IsWorktree   bool    `json:"isWorktree"`
	IsSession    bool    `json:"isSession"`
	IsTemporary  bool    `json:"isTemporary"`
}

// CVWorkspace fetches one workspace.
func (c *Client) CVWorkspace(ctx context.Context, id string) (*CVWorkspace, error) {
	var out CVWorkspace
	if err := c.do(ctx, "GET", "/api/workspaces/"+url.PathEscape(id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CVCompactResult is POST /api/threads/:id/compact's answer.
type CVCompactResult struct {
	Success        bool   `json:"success"`
	CompactedCount int    `json:"compactedCount,omitempty"`
	SavedTokens    int    `json:"savedTokens,omitempty"`
	Code           string `json:"code,omitempty"` // "nothing_to_compact"
	Error          string `json:"error,omitempty"`
}

// CVCompact compacts a thread's context now (the gauge's "Compact now"),
// budgeted against model when set.
func (c *Client) CVCompact(ctx context.Context, threadID, model string) (*CVCompactResult, error) {
	body := map[string]any{}
	if model != "" {
		body["model"] = model
	}
	var out CVCompactResult
	// A long LLM call: the default client's 60s cut a big thread's
	// compaction off mid-way (Discord: xiaoyumuxi), so this runs on
	// CmpCompact's ten-minute client.
	if err := c.slowClient().do(ctx, "POST", "/api/threads/"+url.PathEscape(threadID)+"/compact", body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CVDateSources is a date reference's payload: what the /date/:rangeId
// page lists (DateReferencePage's DateSources).
type CVDateSources struct {
	Threads []struct {
		ID            string `json:"id"`
		Title         string `json:"title"`
		LastMessageAt string `json:"lastMessageAt"`
	} `json:"threads"`
	ScheduledTasks []struct {
		ID            string  `json:"id"`
		Name          string  `json:"name"`
		DueAt         string  `json:"dueAt"`
		ThreadID      *string `json:"threadId"`
		Projected     bool    `json:"projected"`
		PreviouslyRun bool    `json:"previouslyRun"`
	} `json:"scheduledTasks"`
	WorkRecords *struct {
		HasMore bool `json:"hasMore"`
		Facts   []struct {
			Title         string  `json:"title"`
			Quote         string  `json:"quote"`
			State         string  `json:"state"`
			EventDate     *string `json:"eventDate"`
			DueDate       *string `json:"dueDate"`
			CompletedDate *string `json:"completedDate"`
			ThreadID      string  `json:"threadId"`
			MessageID     string  `json:"messageId"`
		} `json:"facts"`
	} `json:"workRecords"`
	ScheduleErrors []struct {
		ID    string `json:"id"`
		Error string `json:"error"`
	} `json:"scheduleErrors"`
	SchedulesHaveMore bool `json:"schedulesHaveMore"`
	RunHistory        *struct {
		Runs []struct {
			ID               string  `json:"id"`
			Name             string  `json:"name"`
			Status           string  `json:"status"`
			ThreadID         *string `json:"threadId"`
			StartedAt        string  `json:"startedAt"`
			CompletedAt      *string `json:"completedAt"`
			Error            string  `json:"error"`
			ResultPreview    string  `json:"resultPreview"`
			PreviewTruncated bool    `json:"previewTruncated"`
		} `json:"runs"`
		HasMore bool     `json:"hasMore"`
		Errors  []string `json:"errors"`
	} `json:"runHistory"`
	HasMore bool `json:"hasMore"`
}

// CVResolveDate is GET /api/refs/resolve?uri=alma://date/<rangeId>.
func (c *Client) CVResolveDate(ctx context.Context, rangeID string) (*CVDateSources, error) {
	var out struct {
		Payload json.RawMessage `json:"payload"`
	}
	uri := "alma://date/" + url.PathEscape(rangeID)
	if err := c.do(ctx, "GET", "/api/refs/resolve?uri="+url.QueryEscape(uri), nil, &out); err != nil {
		return nil, err
	}
	var src CVDateSources
	if len(out.Payload) > 0 {
		if err := json.Unmarshal(out.Payload, &src); err != nil {
			return nil, err
		}
	}
	return &src, nil
}

// CVDateCalendar is GET /api/refs/date-calendar: the host calendar's
// events in the range (read-only; may ask the OS for permission).
type CVDateCalendar struct {
	Status  string `json:"status"`
	HasMore bool   `json:"hasMore"`
	Error   string `json:"error"`
	Events  []struct {
		Title      string `json:"title"`
		StartDate  string `json:"startDate"`
		EndDate    string `json:"endDate"`
		Calendar   string `json:"calendar"`
		Identifier string `json:"identifier"`
	} `json:"events"`
}

func (c *Client) CVDateCalendar(ctx context.Context, rangeID string) (*CVDateCalendar, error) {
	var out CVDateCalendar
	if err := c.do(ctx, "GET", "/api/refs/date-calendar?rangeId="+url.QueryEscape(rangeID), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CVIndexTime is POST /api/refs/time-index: one page of indexing a
// thread's original time records; a nil NextOffset ends it.
func (c *Client) CVIndexTime(ctx context.Context, threadID string, offset, chunkOffset int) (next, nextChunk *int, err error) {
	var out struct {
		NextOffset      *int `json:"nextOffset"`
		NextChunkOffset *int `json:"nextChunkOffset"`
	}
	err = c.do(ctx, "POST", "/api/refs/time-index", map[string]any{"threadId": threadID, "offset": offset, "chunkOffset": chunkOffset}, &out)
	return out.NextOffset, out.NextChunkOffset, err
}

// WorkspaceFavicon is the project's own icon as a data: URL, "" for none
// (GET /api/workspaces/:id/favicon).
func (c *Client) WorkspaceFavicon(ctx context.Context, id string) (string, error) {
	var out struct {
		DataURL *string `json:"dataUrl"`
	}
	if err := c.do(ctx, "GET", "/api/workspaces/"+url.PathEscape(id)+"/favicon", nil, &out); err != nil || out.DataURL == nil {
		return "", err
	}
	return *out.DataURL, nil
}
