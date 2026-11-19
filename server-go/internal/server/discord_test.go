package server

import (
	"reflect"
	"testing"

	"github.com/yetone/alma/server-go/internal/router"
)

func TestDiscordChildEnv(t *testing.T) {
	t.Setenv("ALMA_NODE_DISCORD", "")
	env := []string{"A=1", "ALMA_GO_DISCORD_URL=http://stale", "ALMA_GO_DISCORD_BRAIN=1"}
	if got := discordChildEnv(env, router.New(""), 23001); !reflect.DeepEqual(got, []string{"A=1", "ALMA_GO_DISCORD_URL=http://127.0.0.1:23001", "ALMA_GO_DISCORD_BRAIN=1"}) {
		t.Fatalf("on: %v", got)
	}
	if got := discordChildEnv(env, router.New("-discord"), 23001); !reflect.DeepEqual(got, []string{"A=1"}) {
		t.Fatalf("off: %v", got)
	}
	// The kill switch keeps the whole bot, wire and brain, in Node.
	t.Setenv("ALMA_NODE_DISCORD", "1")
	if got := discordChildEnv(env, router.New(""), 23001); !reflect.DeepEqual(got, []string{"A=1"}) {
		t.Fatalf("kill switch: %v", got)
	}
}
