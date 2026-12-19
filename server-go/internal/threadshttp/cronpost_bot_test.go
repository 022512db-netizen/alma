package threadshttp

import (
	"context"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// A bot routine's card in the bot's DM is authored by the bot; a routine
// of another agent, or the default agent's, carries no bot author.
func TestRoutineBotAuthor(t *testing.T) {
	author := func(id string) *jsonx.Object {
		if id == "" {
			return nil
		}
		o := jsonx.NewObject()
		o.Set("botId", id)
		o.Set("name", "Designer")
		return o
	}
	threads := map[string]string{"dm-d": "bot_d", "main": "", "alma-dm": "alma"}
	s := &Service{ThreadBotAuthor: func(_ context.Context, tid string) *jsonx.Object { return author(threads[tid]) }}
	meta := func(botID string) *jsonx.Object {
		o := jsonx.NewObject()
		if botID != "" {
			o.Set("botId", botID)
		}
		return o
	}
	if ba := s.routineBotAuthor(context.Background(), "dm-d", meta("bot_d")); ba == nil || ba.Val("botId") != "bot_d" {
		t.Fatalf("bot routine: %v", ba)
	}
	if ba := s.routineBotAuthor(context.Background(), "dm-d", meta("")); ba == nil {
		t.Fatal("a routine posted in a bot's DM is the bot's")
	}
	if ba := s.routineBotAuthor(context.Background(), "dm-d", meta("bot_x")); ba != nil {
		t.Fatalf("another bot's routine got this bot's author: %v", ba)
	}
	for _, tid := range []string{"main", "alma-dm"} {
		if ba := s.routineBotAuthor(context.Background(), tid, meta("")); ba != nil {
			t.Fatalf("%s: %v", tid, ba)
		}
	}
	if ba := (&Service{}).routineBotAuthor(context.Background(), "dm-d", meta("bot_d")); ba != nil {
		t.Fatal("no hook")
	}
}
