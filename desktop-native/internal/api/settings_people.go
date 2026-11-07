package api

import (
	"context"
	"io"
	"net/http"
	"net/url"
)

// People profiles (electron/people routes, PeopleSettings.tsx).

// PersonFrontmatter holds a person's platform identities.
type PersonFrontmatter struct {
	TelegramID      string         `json:"telegram_id,omitempty"`
	DiscordID       string         `json:"discord_id,omitempty"`
	DiscordUsername string         `json:"discord_username,omitempty"`
	FeishuID        string         `json:"feishu_id,omitempty"`
	Username        string         `json:"username,omitempty"`
	TeamMemberID    string         `json:"team_member_id,omitempty"`
	A2Extra         map[string]any `json:"-"` // a2_settings.go: the other keys, kept on save
}

// PersonProfile is one GET /api/people entry.
type PersonProfile struct {
	Name        string            `json:"name"`
	Content     string            `json:"content"`
	Frontmatter PersonFrontmatter `json:"frontmatter"`
	HasAvatar   bool              `json:"hasAvatar"`
}

func (c *Client) People(ctx context.Context) ([]PersonProfile, error) {
	var out []PersonProfile
	err := c.do(ctx, "GET", "/api/people", nil, &out)
	return out, err
}

// SavePerson creates or replaces a profile.
func (c *Client) SavePerson(ctx context.Context, name, content string, fm PersonFrontmatter) error {
	return c.do(ctx, "PUT", "/api/people/"+url.PathEscape(name), map[string]any{"content": content, "frontmatter": fm}, nil)
}

func (c *Client) DeletePerson(ctx context.Context, name string) error {
	return c.do(ctx, "DELETE", "/api/people/"+url.PathEscape(name), nil, nil)
}

// UploadPersonAvatar sends an image as a data: URL.
func (c *Client) UploadPersonAvatar(ctx context.Context, name, dataURL string) error {
	return c.do(ctx, "POST", "/api/people/"+url.PathEscape(name)+"/avatar", map[string]string{"data": dataURL}, nil)
}

func (c *Client) DeletePersonAvatar(ctx context.Context, name string) error {
	return c.do(ctx, "DELETE", "/api/people/"+url.PathEscape(name)+"/avatar", nil, nil)
}

// PersonAvatar fetches the avatar image's bytes.
func (c *Client) PersonAvatar(ctx context.Context, name string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", c.Base+"/api/people/"+url.PathEscape(name)+"/avatar", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, &Error{Status: resp.StatusCode, Message: resp.Status}
	}
	return io.ReadAll(resp.Body)
}
