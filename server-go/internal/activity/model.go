package activity

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/toolgen"
)

// Model is what the B87b routes add to Service: the tool model and the
// memory push, the routes that call the model, and the suggestions cache.
type Model struct {
	// Tool builds the tool model (nil defers the model routes).
	Tool *toolgen.Service
	// MemoryPush is POST /__alma_go/activity/memory-push: Node adds an
	// analysed session's memory candidates (memoryService + local
	// embedding model).
	MemoryPush func(ctx context.Context, body json.RawMessage) error

	sugg suggestCache
}

func (s *Service) registerModel(r *router.Registry, p string) {
	r.Handle(http.MethodGet, p+"/report/:dateKey", Group, false, s.report)
	r.Handle(http.MethodGet, p+"/suggestions", Group, false, s.suggestions)
	r.Handle(http.MethodPost, p+"/sessions/:id/analyze", Group, false, s.analyze)
}
