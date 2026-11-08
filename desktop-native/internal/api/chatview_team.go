package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// The Team page's channel API (teamApiClient.ts): channels with their
// kind/archive/generating flags, channel messages, submit, search, the
// draft proposed by this machine's Alma, and the organizer's channel
// actions. The Settings → Team calls live in settings_team.go.

// CVTeamChannel is one channel as GET /api/team/channels lists it.
type CVTeamChannel struct {
	ThreadID      string  `json:"threadId"`
	Name          string  `json:"name"`
	Kind          string  `json:"kind"` // channel | thread
	CreatedAt     string  `json:"createdAt"`
	ArchivedAt    *string `json:"archivedAt"`
	Generating    bool    `json:"generating"`
	MessageCount  int     `json:"messageCount"`
	LastMessageAt *string `json:"lastMessageAt"`
}

// CVTeamAuthor is metadata.teamAuthor: who posted a person's message.
type CVTeamAuthor struct {
	MemberID string  `json:"memberId"`
	Name     string  `json:"name"`
	Avatar   *string `json:"avatar"`
}

// CVTeamMeta is the message metadata the Team page reads.
type CVTeamMeta struct {
	TeamAuthor    *CVTeamAuthor `json:"teamAuthor"`
	SlotID        *string       `json:"slotId"`
	ReplyToSlotID *string       `json:"replyToSlotId"`
	Quote         *string       `json:"quote"`
}

// CVTeamMessage is a channel message (people's posts and the team's Alma).
type CVTeamMessage struct {
	ID        string     `json:"id"`
	ThreadID  string     `json:"threadId"`
	Role      string     `json:"role"`
	Parts     []Part     `json:"parts"`
	Timestamp string     `json:"timestamp"`
	Metadata  CVTeamMeta `json:"metadata"`
	// Search hits only.
	ChannelName string `json:"channelName"`
	ChannelKind string `json:"channelKind"`
}

// Slot is metadata.slotId ?? id.
func (m *CVTeamMessage) Slot() string {
	if m.Metadata.SlotID != nil && *m.Metadata.SlotID != "" {
		return *m.Metadata.SlotID
	}
	return m.ID
}

// CVTeamDraft is a submission proposed by this machine's Alma.
type CVTeamDraft struct {
	ThreadID      string  `json:"threadId"`
	Text          string  `json:"text"`
	ReplyToSlotID *string `json:"replyToSlotId"`
	CreatedAt     string  `json:"createdAt"`
}

// CVTeamSubmitFile is an image going out with a post.
type CVTeamSubmitFile struct {
	URL       string `json:"url"`
	MediaType string `json:"mediaType"`
	Filename  string `json:"filename,omitempty"`
}

// CVTeamSubmit is POST /channels/:id/submit's body.
type CVTeamSubmit struct {
	Text          string             `json:"text"`
	Files         []CVTeamSubmitFile `json:"files"`
	ReplyToSlotID *string            `json:"replyToSlotId"`
	Quote         *string            `json:"quote"`
	AskTeamAlma   bool               `json:"askTeamAlma"`
}

// CVTeamSubmitResult says whether the team's Alma was asked and, when it
// stayed quiet, why (rate_member | rate_channel | silent | …).
type CVTeamSubmitResult struct {
	Asked   bool   `json:"asked"`
	Steered bool   `json:"steered"`
	Reason  string `json:"reason"`
}

// CVTeamStatusCounts is the part of /api/team/status the settings types
// leave out: the host's member and channel counts.
type CVTeamStatusCounts struct {
	Host struct {
		ConnectedMembers int `json:"connectedMembers"`
		Channels         int `json:"channels"`
		Members          int `json:"members"`
	} `json:"host"`
}

// CVTeamStatus is GET /api/team/status with the host's counts.
func (c *Client) CVTeamStatus(ctx context.Context) (*TeamStatus, *CVTeamStatusCounts, error) {
	var raw json.RawMessage
	if err := c.do(ctx, "GET", "/api/team/status", nil, &raw); err != nil {
		return nil, nil, err
	}
	var st TeamStatus
	var counts CVTeamStatusCounts
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, nil, err
	}
	_ = json.Unmarshal(raw, &counts)
	return &st, &counts, nil
}

// CVTeamChannels is GET /api/team/channels.
func (c *Client) CVTeamChannels(ctx context.Context) ([]CVTeamChannel, error) {
	var out struct {
		Channels []CVTeamChannel `json:"channels"`
	}
	err := c.do(ctx, "GET", "/api/team/channels", nil, &out)
	return out.Channels, err
}

// CVTeamMessages is GET /api/team/channels/:id/messages.
func (c *Client) CVTeamMessages(ctx context.Context, threadID string) ([]CVTeamMessage, error) {
	var out struct {
		Messages []CVTeamMessage `json:"messages"`
	}
	err := c.do(ctx, "GET", "/api/team/channels/"+url.PathEscape(threadID)+"/messages", nil, &out)
	return out.Messages, err
}

// CVTeamSubmit is POST /api/team/channels/:id/submit.
func (c *Client) CVTeamSubmit(ctx context.Context, threadID string, in CVTeamSubmit) (*CVTeamSubmitResult, error) {
	if in.Files == nil {
		in.Files = []CVTeamSubmitFile{}
	}
	var out CVTeamSubmitResult
	if err := c.do(ctx, "POST", "/api/team/channels/"+url.PathEscape(threadID)+"/submit", in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CVTeamSearch is GET /api/team/search?q=: every channel, newest first.
func (c *Client) CVTeamSearch(ctx context.Context, q string) ([]CVTeamMessage, error) {
	var out struct {
		Results []CVTeamMessage `json:"results"`
	}
	err := c.do(ctx, "GET", "/api/team/search?q="+url.QueryEscape(q), nil, &out)
	return out.Results, err
}

// CVTeamDraft is GET /api/team/drafts (nil when there is none).
func (c *Client) CVTeamDraft(ctx context.Context) (*CVTeamDraft, error) {
	var out struct {
		Draft *CVTeamDraft `json:"draft"`
	}
	err := c.do(ctx, "GET", "/api/team/drafts", nil, &out)
	return out.Draft, err
}

// CVTeamClearDraft is DELETE /api/team/drafts.
func (c *Client) CVTeamClearDraft(ctx context.Context) error {
	return c.do(ctx, "DELETE", "/api/team/drafts", nil, nil)
}

// CVTeamCreateChannel is POST /api/team/host/channels.
func (c *Client) CVTeamCreateChannel(ctx context.Context, name string) (*CVTeamChannel, error) {
	var out struct {
		Channel CVTeamChannel `json:"channel"`
	}
	if err := c.do(ctx, "POST", "/api/team/host/channels", map[string]any{"name": name}, &out); err != nil {
		return nil, err
	}
	return &out.Channel, nil
}

// CVTeamShareThread is POST /api/team/host/channels/share.
func (c *Client) CVTeamShareThread(ctx context.Context, threadID string) (*CVTeamChannel, error) {
	var out struct {
		Channel CVTeamChannel `json:"channel"`
	}
	if err := c.do(ctx, "POST", "/api/team/host/channels/share", map[string]any{"threadId": threadID}, &out); err != nil {
		return nil, err
	}
	return &out.Channel, nil
}

// CVTeamSetArchived is PUT /api/team/host/channels/:id/archived.
func (c *Client) CVTeamSetArchived(ctx context.Context, threadID string, archived bool) (*CVTeamChannel, error) {
	var out struct {
		Channel CVTeamChannel `json:"channel"`
	}
	if err := c.do(ctx, "PUT", "/api/team/host/channels/"+url.PathEscape(threadID)+"/archived", map[string]any{"archived": archived}, &out); err != nil {
		return nil, err
	}
	return &out.Channel, nil
}

// CVTeamUploadedImage is POST /api/attachments/image's answer.
type CVTeamUploadedImage struct {
	URL       string `json:"url"`
	Filename  string `json:"filename"`
	MediaType string `json:"mediaType"`
}

// CVTeamUploadImage is apiClient.uploadAttachmentImage: the raw image goes
// to this machine's gallery, typed by its media type.
func (c *Client) CVTeamUploadImage(ctx context.Context, body []byte, mediaType string) (*CVTeamUploadedImage, error) {
	if mediaType == "" {
		mediaType = "application/octet-stream"
	}
	req, err := http.NewRequestWithContext(ctx, "POST", c.Base+"/api/attachments/image", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", mediaType)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		if e.Error == "" {
			e.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return nil, &Error{Status: resp.StatusCode, Message: e.Error}
	}
	var out CVTeamUploadedImage
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CVTeamFetchFile reads a channel image: a /api/team/files/ route is this
// machine's (resolveFileUrl), anything else is fetched as given.
func (c *Client) CVTeamFetchFile(ctx context.Context, u string) ([]byte, error) {
	if strings.HasPrefix(u, "/api/team/files/") {
		u = c.Base + u
	}
	req, err := http.NewRequestWithContext(ctx, "GET", c.Own(u), nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, &Error{Status: resp.StatusCode, Message: fmt.Sprintf("HTTP %d", resp.StatusCode)}
	}
	return io.ReadAll(resp.Body)
}
