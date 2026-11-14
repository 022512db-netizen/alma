package nodebridge

import (
	"context"
	"fmt"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// LocalEmbeddings runs one op on Node's localEmbeddingService
// (electron/go-b81-bridge.ts): "unload" releases a model about to be
// deleted (hfId); "download" starts loading modelID in the background and
// broadcasts its progress.
func (c *Client) LocalEmbeddings(ctx context.Context, op, id string) error {
	if op != "unload" && op != "download" {
		return fmt.Errorf("nodebridge: unknown local-embeddings op %q", op)
	}
	b := jsonx.NewObject()
	b.Set("op", op)
	b.Set("id", id)
	v, err := c.call(ctx, "/__alma_go/local-embeddings", b)
	if err != nil {
		return err
	}
	if o, _ := jsonx.AsObject(v); o == nil || o.Val("ok") != true {
		return fmt.Errorf("nodebridge: local-embeddings: bad answer")
	}
	return nil
}
