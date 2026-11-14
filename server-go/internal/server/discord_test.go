package server

import (
	"reflect"
	"testing"

	"github.com/yetone/alma/server-go/internal/router"
)

func TestDiscordChildEnv(t *testing.T) {
	env := []string{"A=1", "ALMA_GO_DISCORD_URL=http://stale"}
	if got := discordChildEnv(env, router.New(""), 23001); !reflect.DeepEqual(got, []string{"A=1", "ALMA_GO_DISCORD_URL=http://127.0.0.1:23001"}) {
		t.Fatalf("on: %v", got)
	}
	if got := discordChildEnv(env, router.New("-discord"), 23001); !reflect.DeepEqual(got, []string{"A=1"}) {
		t.Fatalf("off: %v", got)
	}
}
