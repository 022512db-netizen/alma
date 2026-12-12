package providers

// G430: POST /api/providers/:id/models/fetch woke Node with no why. Each
// hand-off now says one, a fixed phrase of the code (never a URL, a key,
// a model id or an error's text).

import (
	"errors"

	"github.com/yetone/alma/server-go/internal/httpx"
)

// fetchErrWhy is why get left a request to Node.
func fetchErrWhy(err error) string {
	if w := UnportedWhy(err); w != "" {
		return "fetch: " + w
	}
	if errors.Is(err, errUnported) {
		return "fetch: unported input"
	}
	return "fetch: transport"
}

// fetchDefer keeps a deferral err already says why for, else defers with
// why.
func fetchDefer(err error, why string) error {
	if httpx.DeferWhy(err) != "" {
		return err
	}
	return httpx.DeferBecause(why)
}
