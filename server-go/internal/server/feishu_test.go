package server

import (
	"reflect"
	"testing"

	"github.com/yetone/alma/server-go/internal/router"
)

func TestFeishuChildEnv(t *testing.T) {
	t.Setenv("ALMA_NODE_FEISHU", "")
	env := []string{"A=1", "ALMA_GO_FEISHU_URL=http://stale", "ALMA_GO_FEISHU_BRAIN=1"}
	if got := feishuChildEnv(env, router.New(""), 23001); !reflect.DeepEqual(got, []string{"A=1", "ALMA_GO_FEISHU_URL=http://127.0.0.1:23001", "ALMA_GO_FEISHU_BRAIN=1"}) {
		t.Fatalf("on: %v", got)
	}
	if got := feishuChildEnv(env, router.New("-feishu"), 23001); !reflect.DeepEqual(got, []string{"A=1"}) {
		t.Fatalf("off: %v", got)
	}
	// The kill switch keeps the whole bot, brain included, in Node.
	t.Setenv("ALMA_NODE_FEISHU", "1")
	if got := feishuChildEnv(env, router.New(""), 23001); !reflect.DeepEqual(got, []string{"A=1"}) {
		t.Fatalf("kill switch: %v", got)
	}
}
