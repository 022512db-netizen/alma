package api

import (
	"context"
	"net/url"
)

// CustomTheme is a user's Base46 color scheme (/api/custom-themes).
type CustomTheme struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	DisplayName string            `json:"displayName"`
	Type        string            `json:"type"`
	Base30      map[string]string `json:"base30"`
	Base16      map[string]string `json:"base16"`
	BasedOn     string            `json:"basedOn,omitempty"`
	CreatedAt   string            `json:"createdAt,omitempty"`
	UpdatedAt   string            `json:"updatedAt,omitempty"`
}

// CustomThemeInput is the body of a create or an update.
type CustomThemeInput struct {
	Name        string            `json:"name"`
	DisplayName string            `json:"displayName"`
	Type        string            `json:"type"`
	Base30      map[string]string `json:"base30"`
	Base16      map[string]string `json:"base16"`
	BasedOn     string            `json:"basedOn,omitempty"`
}

// PluginTheme is a theme a plugin contributes (/api/plugin-themes).
type PluginTheme struct {
	ID            string            `json:"id"`
	PluginID      string            `json:"pluginId"`
	Name          string            `json:"name"`
	DisplayName   string            `json:"displayName"`
	Type          string            `json:"type"`
	Description   string            `json:"description,omitempty"`
	Author        string            `json:"author,omitempty"`
	PreviewColors []string          `json:"previewColors"`
	Colors        map[string]string `json:"colors,omitempty"`
}

// PluginThemes is GET /api/plugin-themes.
type PluginThemes struct {
	Themes         []PluginTheme `json:"themes"`
	DarkThemes     []PluginTheme `json:"darkThemes"`
	LightThemes    []PluginTheme `json:"lightThemes"`
	CurrentThemeID *string       `json:"currentThemeId"`
}

func (c *Client) CustomThemes(ctx context.Context) ([]CustomTheme, error) {
	var out []CustomTheme
	err := c.do(ctx, "GET", "/api/custom-themes", nil, &out)
	return out, err
}

func (c *Client) CreateCustomTheme(ctx context.Context, in CustomThemeInput) (*CustomTheme, error) {
	var out CustomTheme
	if err := c.do(ctx, "POST", "/api/custom-themes", in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UpdateCustomTheme(ctx context.Context, id string, in CustomThemeInput) (*CustomTheme, error) {
	var out CustomTheme
	if err := c.do(ctx, "PUT", "/api/custom-themes/"+url.PathEscape(id), in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteCustomTheme(ctx context.Context, id string) error {
	return c.do(ctx, "DELETE", "/api/custom-themes/"+url.PathEscape(id), nil, nil)
}

func (c *Client) PluginThemes(ctx context.Context) (*PluginThemes, error) {
	var out PluginThemes
	if err := c.do(ctx, "GET", "/api/plugin-themes", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) PluginTheme(ctx context.Context, id string) (*PluginTheme, error) {
	var out PluginTheme
	if err := c.do(ctx, "GET", "/api/plugin-themes/"+url.PathEscape(id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ApplyPluginTheme(ctx context.Context, id string) error {
	return c.do(ctx, "POST", "/api/plugin-themes/"+url.PathEscape(id)+"/apply", nil, nil)
}

func (c *Client) ClearPluginTheme(ctx context.Context) error {
	return c.do(ctx, "POST", "/api/plugin-themes/clear", nil, nil)
}
