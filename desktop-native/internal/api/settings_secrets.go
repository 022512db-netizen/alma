package api

import (
	"context"
	"net/url"
)

// SecretMeta is a stored secret's metadata (electron/server.ts
// /api/secrets): the API never returns values.
type SecretMeta struct {
	Name      string  `json:"name"`
	Note      *string `json:"note"`
	Env       bool    `json:"env"`
	CreatedAt string  `json:"createdAt"`
	UpdatedAt string  `json:"updatedAt"`
	Encrypted bool    `json:"encrypted"`
}

// Secrets lists the stored secrets.
func (c *Client) Secrets(ctx context.Context) ([]SecretMeta, error) {
	var r struct {
		Secrets []SecretMeta `json:"secrets"`
	}
	err := c.do(ctx, "GET", "/api/secrets", nil, &r)
	return r.Secrets, err
}

// SetSecret stores name's value, with its note (nil clears it) and
// whether agent shells get it as an environment variable.
func (c *Client) SetSecret(ctx context.Context, name, value string, note *string, env bool) error {
	return c.do(ctx, "POST", "/api/secrets", map[string]any{"name": name, "value": value, "note": note, "env": env}, nil)
}

// UpdateSecretMeta changes a secret's metadata (patch holds note and/or
// env), leaving its value.
func (c *Client) UpdateSecretMeta(ctx context.Context, name string, patch map[string]any) error {
	body := map[string]any{"name": name}
	for k, v := range patch {
		body[k] = v
	}
	return c.do(ctx, "POST", "/api/secrets", body, nil)
}

// DeleteSecret removes a secret.
func (c *Client) DeleteSecret(ctx context.Context, name string) error {
	return c.do(ctx, "DELETE", "/api/secrets/"+url.PathEscape(name), nil, nil)
}
