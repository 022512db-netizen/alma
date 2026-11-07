package api

import (
	"context"
	"net/http"
)

// C2LinkRefs is referencesApiClient.link(fromUri, toUri, label): the link
// keeps the label it was made with (ReferenceLinkDialog passes the
// candidate's title); an empty label is sent as null.
func (c *Client) C2LinkRefs(ctx context.Context, fromURI, toURI, label string) error {
	var l any
	if label != "" {
		l = label
	}
	return c.do(ctx, http.MethodPost, "/api/refs/link", map[string]any{"fromUri": fromURI, "toUri": toURI, "label": l}, nil)
}
