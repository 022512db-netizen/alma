package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/nodechild"
	"github.com/yetone/alma/server-go/internal/proxy"
)

// TestG252dRelayStatusFeed: an awake Node gets the relay's status through
// relayStatusFeed, which the parker takes for a state feed; the other ops
// stay relayRT's, which are use.
func TestG252dRelayStatusFeed(t *testing.T) {
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer node.Close()
	var reasons []string
	s := &Server{Child: nodechild.New(nodechild.Config{})} // not lazy: Node is up
	s.Bridge = nodebridge.New(func() string {
		reasons = append(reasons, "bridge "+proxy.BridgeCall())
		return strings.TrimPrefix(node.URL, "http://")
	}, "s")
	for _, op := range []string{"status", "pushed"} {
		body := jsonx.NewObject()
		body.Set("op", op)
		if _, err := s.relayRT(context.Background(), body); err != nil {
			t.Fatal(op, err)
		}
	}
	if len(reasons) != 2 || !parkStateFeed(reasons[0]) || parkStateFeed(reasons[1]) {
		t.Fatalf("reasons %q", reasons)
	}
}
