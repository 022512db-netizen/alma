package server

import (
	"reflect"
	"testing"

	"github.com/yetone/alma/server-go/internal/router"
)

func TestWeixinChildEnv(t *testing.T) {
	t.Setenv("ALMA_NODE_WEIXIN", "")
	env := []string{"A=1", "ALMA_GO_WEIXIN_URL=http://stale", "ALMA_GO_WEIXIN_BRAIN=1"}
	if got := weixinChildEnv(env, router.New(""), 23001); !reflect.DeepEqual(got, []string{"A=1", "ALMA_GO_WEIXIN_URL=http://127.0.0.1:23001", "ALMA_GO_WEIXIN_BRAIN=1"}) {
		t.Fatalf("on: %v", got)
	}
	if got := weixinChildEnv(env, router.New("-weixin"), 23001); !reflect.DeepEqual(got, []string{"A=1"}) {
		t.Fatalf("off: %v", got)
	}
	// The kill switch keeps the whole bot, brain included, in Node.
	t.Setenv("ALMA_NODE_WEIXIN", "1")
	if got := weixinChildEnv(env, router.New(""), 23001); !reflect.DeepEqual(got, []string{"A=1"}) {
		t.Fatalf("kill switch: %v", got)
	}
}
