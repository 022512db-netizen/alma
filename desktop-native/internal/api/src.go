package api

// Sources, citations and references (the src area): the reference chip's
// unlink and the Outputs & Sources panel's attachment path lookup.

import (
	"context"
	"net/http"
	"net/url"
)

// SrcUnlink removes the manual reference edge fromURI → toURI
// (referencesApiClient.unlink: POST /api/refs/unlink).
func (c *Client) SrcUnlink(ctx context.Context, fromURI, toURI string) error {
	return c.do(ctx, http.MethodPost, "/api/refs/unlink", map[string]string{"fromUri": fromURI, "toUri": toURI}, nil)
}

// SrcResolveAttachmentPath is workspaceApiClient.resolveAttachmentPath: the
// file on disk a gallery-cache attachment URL serves, or "".
func (c *Client) SrcResolveAttachmentPath(ctx context.Context, attachmentURL string) (string, error) {
	var out struct {
		Path string `json:"path"`
	}
	if err := c.do(ctx, http.MethodGet, "/api/attachments/resolve-path?url="+url.QueryEscape(attachmentURL), nil, &out); err != nil {
		return "", err
	}
	return out.Path, nil
}
