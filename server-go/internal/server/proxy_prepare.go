package server

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/llmproxy"
	"github.com/yetone/alma/server-go/internal/providers"
)

// G271: the Anthropic proxy route's prepare step in Go (llmproxy
// prepare.go). It reads the provider row, Go's capability resolution, the
// ACP session manager Go runs (nil while Node owns the agents: Node's
// prepare then), and the bundled Node runtime the OpenAI SDK's headers
// name (almapack's VERSION file; a dev build has none: Node's prepare).
func (s *Server) proxyPreparer() *llmproxy.Preparer {
	runtime := sync.OnceValues(func() (llmproxy.Runtime, bool) {
		if !filepath.IsAbs(s.nodeBin) {
			return llmproxy.Runtime{}, false
		}
		b, err := os.ReadFile(filepath.Join(filepath.Dir(filepath.Dir(s.nodeBin)), "VERSION"))
		if err != nil {
			return llmproxy.Runtime{}, false
		}
		return llmproxy.ParseRuntime(b)
	})
	return &llmproxy.Preparer{
		Row: func(ctx context.Context, id string) (*jsonx.Object, error) {
			db := s.DB()
			if db == nil {
				return nil, errors.New("no database")
			}
			return providers.ByID(ctx, db, id)
		},
		Caps: func(ctx context.Context, providerID, model string) (*jsonx.Object, bool) {
			db := s.DB()
			if db == nil {
				return nil, false
			}
			caps, why := s.turnCaps(ctx, db, "", providerID, model)
			return caps, why == "" && caps != nil
		},
		ACP: func() llmproxy.LinkedModels {
			if s.ACP == nil {
				return nil
			}
			if m := s.ACP.Manager(); m != nil {
				return m
			}
			return nil
		},
		Runtime:   runtime,
		LookupEnv: os.LookupEnv,
		Copilot: func() llmproxy.CopilotTokens { // G276
			if s.Copilot == nil {
				return nil
			}
			return s.Copilot
		},
	}
}
