package nodebridge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G19: while the lazy Node child is idle, the cache notifications reach
// no Node, and the rest still do (which starts it, through the address).
func TestIdleNotificationsSkipNode(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	var addrs atomic.Int32
	c := New(func() string { addrs.Add(1); return strings.TrimPrefix(srv.URL, "http://") }, "s")
	idle := true
	c.Idle = func() bool { return idle }
	var seen *jsonx.Object
	c.IdleSettings = func(_, cur *jsonx.Object) { seen = cur }
	ctx := context.Background()
	cur := jsonx.NewObject()
	cur.Set("telegram", jsonx.NewObject())
	for name, err := range map[string]error{
		"SettingsWritten":       c.SettingsWritten(ctx, jsonx.NewObject(), cur),
		"SettingsReset":         c.SettingsReset(ctx),
		"MCPState":              c.MCPState(ctx, jsonx.NewObject()),
		"MCPEvent":              c.MCPEvent(ctx, "x", jsonx.NewObject()),
		"ProviderModelsWritten": c.ProviderModelsWritten(ctx, nil),
		"SecretsWritten":        c.SecretsWritten(ctx),
		"ToolCookiesWritten":    c.ToolCookiesWritten(ctx),
		"RefsEffect":            c.RefsEffect(ctx, nil, "t", nil),
	} {
		if err != nil {
			t.Errorf("%s while idle: %v", name, err)
		}
	}
	c.PhoneSeen()
	patch := jsonx.NewObject()
	patch.Set("patch", jsonx.NewObject())
	if err := c.SkillsEffect(ctx, patch); err != nil {
		t.Fatal(err)
	}
	ready, push, err := c.MobilePushStatus(ctx)
	if err != nil || !ready || push {
		t.Fatalf("MobilePushStatus idle = %v %v %v, want ready, not push-capable", ready, push, err)
	}
	if seen != cur {
		t.Fatal("IdleSettings did not get the written settings")
	}
	if n := hits.Load() + addrs.Load(); n != 0 {
		t.Fatalf("idle notifications reached Node %d times", n)
	}

	// An unindex writes the database in Node: it still goes there.
	unindex := jsonx.NewObject()
	unindex.Set("unindex", "s1")
	_ = c.SkillsEffect(ctx, unindex)
	if hits.Load() != 1 {
		t.Fatalf("a non-cache skills effect while idle: %d Node hits, want 1", hits.Load())
	}

	// Once the child is asked for, every notification goes to Node.
	idle = false
	seen = nil
	_ = c.SettingsWritten(ctx, jsonx.NewObject(), cur)
	_ = c.ProviderModelsWritten(ctx, nil)
	if seen != nil || hits.Load() != 3 {
		t.Fatalf("after the wake: IdleSettings %v, Node hits %d (want nil, 3)", seen, hits.Load())
	}
}
