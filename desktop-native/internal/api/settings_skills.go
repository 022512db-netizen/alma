package api

import (
	"context"
	"net/http"
	"net/url"
)

// The Skills settings endpoints (src/services/skillsApiClient.ts).

// SKSkill is a Skill (src/types/skill.ts). The list omits content.
type SKSkill struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	License     string `json:"license,omitempty"`
	Content     string `json:"content"`
	Path        string `json:"path"`
	Source      string `json:"source"`
	Enabled     bool   `json:"enabled"`
	SortOrder   int    `json:"sortOrder"`
}

// SKSkills is GET /api/skills.
func (c *Client) SKSkills(ctx context.Context) ([]SKSkill, error) {
	var out struct {
		Skills []SKSkill `json:"skills"`
	}
	err := c.do(ctx, http.MethodGet, "/api/skills", nil, &out)
	return out.Skills, err
}

// SKGet is GET /api/skills/:id (with content).
func (c *Client) SKGet(ctx context.Context, id string) (SKSkill, error) {
	var out SKSkill
	err := c.do(ctx, http.MethodGet, "/api/skills/"+url.PathEscape(id), nil, &out)
	return out, err
}

// SKSetEnabled is PUT /api/skills/:id {enabled}.
func (c *Client) SKSetEnabled(ctx context.Context, id string, enabled bool) (SKSkill, error) {
	var out SKSkill
	err := c.do(ctx, http.MethodPut, "/api/skills/"+url.PathEscape(id), map[string]any{"enabled": enabled}, &out)
	return out, err
}

// SKDelete is DELETE /api/skills/:id.
func (c *Client) SKDelete(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/skills/"+url.PathEscape(id), nil, nil)
}

// SKRefresh is POST /api/skills/refresh.
func (c *Client) SKRefresh(ctx context.Context) ([]SKSkill, error) {
	var out struct {
		Skills []SKSkill `json:"skills"`
	}
	err := c.do(ctx, http.MethodPost, "/api/skills/refresh", map[string]any{}, &out)
	return out.Skills, err
}

// SKPath is GET /api/skills-path.
func (c *Client) SKPath(ctx context.Context) (string, error) {
	var out struct {
		PersonalPath string `json:"personalPath"`
	}
	err := c.do(ctx, http.MethodGet, "/api/skills-path", nil, &out)
	return out.PersonalPath, err
}
