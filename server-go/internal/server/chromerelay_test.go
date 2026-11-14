package server

import (
	"reflect"
	"testing"

	"github.com/yetone/alma/server-go/internal/router"
)

func TestChromeRelayChildEnv(t *testing.T) {
	env := []string{"A=1", "ALMA_GO_CHROME_RELAY_URL=http://stale"}
	if got := chromeRelayChildEnv(env, router.New(""), 23001); !reflect.DeepEqual(got, []string{"A=1", "ALMA_GO_CHROME_RELAY_URL=http://127.0.0.1:23001"}) {
		t.Fatalf("on: %v", got)
	}
	if got := chromeRelayChildEnv(env, router.New("-chrome-relay"), 23001); !reflect.DeepEqual(got, []string{"A=1"}) {
		t.Fatalf("off: %v", got)
	}
}
