package threadshttp

import (
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
)

// TestG375AckDefer: an ack left to Node is still ErrCronPostDefer and says
// why.
func TestG375AckDefer(t *testing.T) {
	var err error = ackDefer("message not JSON")
	if !errors.Is(err, ErrCronPostDefer) || httpx.DeferWhy(err) != "message not JSON" {
		t.Fatalf("%v: why %q", err, httpx.DeferWhy(err))
	}
}
