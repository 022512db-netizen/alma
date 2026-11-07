package api

import (
	"context"
	"net/http"
	"net/url"
)

// SzSkillsIn is GET /api/skills?workspacePath=… — the skills visible from
// one project, its own .alma/skills included (useSkills(workspacePath)).
func (c *Client) SzSkillsIn(ctx context.Context, workspacePath string) ([]SKSkill, error) {
	if workspacePath == "" {
		return c.SKSkills(ctx)
	}
	var out struct {
		Skills []SKSkill `json:"skills"`
	}
	err := c.do(ctx, http.MethodGet, "/api/skills?workspacePath="+url.QueryEscape(workspacePath), nil, &out)
	return out.Skills, err
}
