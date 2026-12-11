package personal

import (
	"context"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/proxy"
)

// G352: a personal host wake names the method that asked (HerdrChats), not
// the op helper every method goes through. Addr answers "" (no Node).
func TestG352BridgeCaller(t *testing.T) {
	var reasons []string
	b := nodebridge.New(func() string {
		reasons = append(reasons, proxy.BridgeCall())
		return ""
	}, "s")
	h := &NodeHost{Call: b.Personal}
	_, _ = h.HerdrChats(context.Background())
	if len(reasons) != 1 || !strings.HasPrefix(reasons[0], "nodebridge.(*Client).Personal") || !strings.HasSuffix(reasons[0], " <- personal.(*NodeHost).HerdrChats") {
		t.Fatal(reasons)
	}
}
