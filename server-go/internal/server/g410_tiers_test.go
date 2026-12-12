package server

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/schema"
	"github.com/yetone/alma/server-go/internal/store"
	"github.com/yetone/alma/server-go/internal/turnprep"
)

// G410: a gateway model that offers service tiers is a Go turn's too: the
// stream part names its tiers and carries Fast's tier hint, the send's
// choice first, then the chat's; a frame without the send's choice (Node's)
// still gives the part back.
func TestG410TierStreamInputs(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	path := filepath.Join(t.TempDir(), "chat_threads.db")
	if _, err := schema.Migrate(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	models := `[{"id":"fast","capabilities":{"reasoning":true,"serviceTiers":["default","priority"]}},` +
		`{"id":"flex","capabilities":{"reasoning":true,"serviceTiers":["flex"]}},` +
		`{"id":"over","capabilityOverrides":{"serviceTiers":[]},"capabilities":{"reasoning":true,"serviceTiers":["priority"]}},` +
		`{"id":"odd","capabilities":{"reasoning":true,"serviceTiers":[1]}}]`
	if _, err := db.Exec(`INSERT INTO providers (id, name, type, api_key, models, enabled, created_at, updated_at, available_models) VALUES ('gw', 'GW', 'openai', 'sk-test', '[]', 1, '', '', ?)`, models); err != nil {
		t.Fatal(err)
	}
	s := &Server{db: db}
	obj := func(js string) *jsonx.Object {
		v, err := jsonx.Parse([]byte(js))
		if err != nil {
			t.Fatal(err)
		}
		o, _ := jsonx.AsObject(v)
		return o
	}
	ctx := context.Background()
	for _, c := range []struct {
		model, thread, history, tiers, headers, why string
	}{
		{"fast", `{"title":"x","fastMode":null}`, `{"fastMode":true}`, `["default","priority"]`, `{"x-alma-service-tier":"priority"}`, ""},
		{"fast", `{"title":"x","fastMode":true}`, `{"fastMode":false}`, `["default","priority"]`, `{"x-alma-service-tier":"default"}`, ""},
		{"fast", `{"title":"x","fastMode":true}`, `{"fastMode":null}`, `["default","priority"]`, `{"x-alma-service-tier":"priority"}`, ""},
		{"fast", `{"title":"x","fastMode":null}`, `{"fastMode":null}`, `["default","priority"]`, `{}`, ""},
		{"fast", `{"title":"x","fastMode":true}`, `{}`, ``, ``, "a model with service tiers (no fastMode in the frame)"},
		{"flex", `{"title":"x","fastMode":true}`, `{}`, `["flex"]`, `{}`, ""},
		{"over", `{"title":"x","fastMode":true}`, `{}`, `[]`, `{}`, ""},
		{"odd", `{"title":"x"}`, `{"fastMode":true}`, ``, ``, "service tiers not a list of names"},
	} {
		got, why := s.turnStreamInputs(ctx, db, "gw", c.model, obj(c.thread), obj(c.history))
		if why != c.why {
			t.Errorf("%s %s: why %q, want %q", c.model, c.history, why, c.why)
			continue
		}
		if got == nil {
			continue
		}
		if g := string(jsonx.Marshal(got.Val("modelServiceTiers"))); g != c.tiers {
			t.Errorf("%s %s: tiers %s, want %s", c.model, c.history, g, c.tiers)
		}
		if g := string(jsonx.Marshal(got.Val("requestHeaders"))); g != c.headers {
			t.Errorf("%s %s %s: headers %s, want %s", c.model, c.thread, c.history, g, c.headers)
		}
	}
}

// G410: a server-started turn takes the last interactive turn's Fast choice
// when it made none (inheritTurnSettings' fastMode).
func TestG410InheritsFast(t *testing.T) {
	s := &Server{}
	ctx := context.Background()
	send := turnprep.EnteredSend{ToolKeys: []any{"Bash"}, FastMode: true}
	if inherited, why := s.inheritSettings(ctx, nil, "t1", &send); inherited || why != "" {
		t.Fatal(inherited, why)
	}
	bg := turnprep.EnteredSend{}
	bg.Facts.HasSource, bg.Facts.Source = true, "background-resume"
	if inherited, why := s.inheritSettings(ctx, nil, "t1", &bg); !inherited || why != "" || bg.FastMode != true {
		t.Fatalf("inherited %v %q, fast %v", inherited, why, bg.FastMode)
	}
	own := turnprep.EnteredSend{FastMode: false}
	own.Facts.HasSource, own.Facts.Source = true, "loop"
	if s.inheritSettings(ctx, nil, "t1", &own); own.FastMode != false {
		t.Fatalf("a turn's own choice was replaced: %v", own.FastMode)
	}
}
