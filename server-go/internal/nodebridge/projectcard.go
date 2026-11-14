package nodebridge

import (
	"context"
	"fmt"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// The project-card consult's calls into Node (POST
// /__alma_go/project-card, electron/go-b72-bridge.ts, B72).

// ConsultReferences is op 'references': projectCardConsult.ts
// buildReferencedSection over refs ([{uri, label}]) — the reference
// providers that resolve alma:// URIs run in Node. A failure there is
// Node's own `.catch(() => '')`, so it comes back as "".
func (c *Client) ConsultReferences(ctx context.Context, refs []any, workspaceID string) (string, error) {
	in := jsonx.NewObject()
	in.Set("op", "references")
	in.Set("refs", refs)
	in.Set("workspaceId", workspaceID)
	v, err := c.callWith(ctx, turnHTTP, "/__alma_go/project-card", in)
	if err != nil {
		return "", err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return "", fmt.Errorf("nodebridge: project-card references: bad answer")
	}
	s, ok := o.Val("section").(string)
	if !ok {
		return "", fmt.Errorf("nodebridge: project-card references: bad answer")
	}
	return s, nil
}

// ProjectCardPropose is op 'propose': the draft route's own POST to
// /api/workspaces/:id/project-card/propose, made by Node when the Go
// handler leaves that proposal to it. It answers the status and the JSON.
func (c *Client) ProjectCardPropose(ctx context.Context, workspaceID string, body *jsonx.Object) (int, any, error) {
	in := jsonx.NewObject()
	in.Set("op", "propose")
	in.Set("workspaceId", workspaceID)
	in.Set("body", body)
	v, err := c.call(ctx, "/__alma_go/project-card", in)
	if err != nil {
		return 0, nil, err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return 0, nil, fmt.Errorf("nodebridge: project-card propose: bad answer")
	}
	st, ok := o.Val("status").(float64)
	if !ok {
		return 0, nil, fmt.Errorf("nodebridge: project-card propose: bad answer")
	}
	return int(st), o.Val("payload"), nil
}
