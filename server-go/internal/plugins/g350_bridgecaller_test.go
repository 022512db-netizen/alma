package plugins

import (
	"context"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/proxy"
)

// G350: a plugin host wake names the route that asked, not the op
// dispatcher every route goes through. Addr answers "" (no Node).
func TestG350BridgeCaller(t *testing.T) {
	var reasons []string
	b := nodebridge.New(func() string {
		reasons = append(reasons, proxy.BridgeCall())
		return ""
	}, "s")
	s := &Service{Host: b.Plugins}
	_, _ = s.op(context.Background(), "state", nil)
	if len(reasons) != 1 || !strings.HasPrefix(reasons[0], "nodebridge.(*Client).Plugins") || !strings.HasSuffix(reasons[0], " <- plugins.TestG350BridgeCaller") {
		t.Fatal(reasons)
	}
}
