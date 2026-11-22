package server

import (
	"reflect"
	"testing"

	"github.com/yetone/alma/server-go/internal/router"
)

func TestWeixinChildEnv(t *testing.T) {
	t.Setenv("ALMA_NODE_WEIXIN", "")
	t.Setenv("ALMA_NODE_CHANNEL_WEIXIN", "")
	t.Setenv("ALMA_NODE_GEN_OWNER", "")
	t.Setenv("ALMA_NODE_GEN_REGISTRY", "")
	env := []string{"A=1", "ALMA_GO_WEIXIN_URL=http://stale", "ALMA_GO_WEIXIN_BRAIN=1", "ALMA_GO_WEIXIN_BOT=1"}
	// G13b: the brain and the WeixinBot transport are Go's.
	if got := weixinChildEnv(env, router.New(""), 23001); !reflect.DeepEqual(got, []string{"A=1", "ALMA_GO_WEIXIN_URL=http://127.0.0.1:23001", "ALMA_GO_WEIXIN_BRAIN=1", "ALMA_GO_WEIXIN_BOT=1"}) {
		t.Fatalf("on: %v", got)
	}
	if got := weixinChildEnv(env, router.New("-weixin"), 23001); !reflect.DeepEqual(got, []string{"A=1"}) {
		t.Fatalf("off: %v", got)
	}
	// The channel kill switch leaves the transport to Node, the brain Go's.
	for _, k := range []string{"ALMA_NODE_CHANNEL_WEIXIN", "ALMA_NODE_GEN_OWNER"} {
		t.Setenv(k, "1")
		if got := weixinChildEnv(env, router.New(""), 23001); !reflect.DeepEqual(got, []string{"A=1", "ALMA_GO_WEIXIN_URL=http://127.0.0.1:23001", "ALMA_GO_WEIXIN_BRAIN=1"}) {
			t.Fatalf("%s: %v", k, got)
		}
		t.Setenv(k, "")
	}
	// The kill switch keeps the whole bot, brain included, in Node.
	t.Setenv("ALMA_NODE_WEIXIN", "1")
	if got := weixinChildEnv(env, router.New(""), 23001); !reflect.DeepEqual(got, []string{"A=1"}) {
		t.Fatalf("kill switch: %v", got)
	}
}
