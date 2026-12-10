package server

import (
	"context"
	"database/sql"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/mcpclient"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/settings"
	"github.com/yetone/alma/server-go/internal/turnprep"
)

// TestG248EnteredPickerless: a pickerless send Go entered is read as the
// WS handler reads it before the shadows compare; a sourced send, a send
// with a pick, a failed read and the kill switch leave it as sent.
func TestG248EnteredPickerless(t *testing.T) {
	db := g23DB(t)
	for _, q := range []string{
		`ALTER TABLE chat_threads ADD COLUMN tools TEXT`,
		`CREATE TABLE app_settings (id TEXT PRIMARY KEY, settings_data TEXT NOT NULL)`,
		`INSERT INTO app_settings VALUES ('default', '{"chat":{"defaultToolSelection":"none"}}')`,
		`INSERT INTO chat_threads (id, title, created_at, updated_at, tools) VALUES ('picked', 't', 'x', 'x', '["Bash","Read"]')`,
		`INSERT INTO chat_threads (id, title, created_at, updated_at, tools) VALUES ('plain', 't', 'x', 'x', NULL)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	s := &Server{MCP: &mcpclient.Manager{}}
	s.Settings = &settings.Service{DB: func() *sql.DB { return db }}
	ctx := context.Background()
	pickerless := func() turnprep.EnteredSend {
		return turnprep.EnteredSend{Model: "p:m", ToolKeys: []any{turnprep.AutoTools}, EnabledMCP: []any{}}
	}
	wire := func(e turnprep.EnteredSend) string {
		return jsonx.MarshalString(e.ToolKeys) + " " + jsonx.MarshalString(e.EnabledMCP)
	}
	asSent := wire(pickerless())

	if got := wire(s.enteredToolSelection(ctx, db, "picked", pickerless())); got != `["Bash","Read"] []` {
		t.Errorf("thread's tools: %s", got)
	}
	if got := wire(s.enteredToolSelection(ctx, db, "plain", pickerless())); got == asSent {
		t.Errorf("default selection: still as sent (%s)", got)
	}
	sourced := pickerless()
	sourced.Facts = nodebridge.TurnEnteredFacts{Source: "cron", HasSource: true}
	if got := wire(s.enteredToolSelection(ctx, db, "picked", sourced)); got != asSent {
		t.Errorf("sourced send read: %s", got)
	}
	pick := turnprep.EnteredSend{Model: "p:m", ToolKeys: []any{"Bash"}, EnabledMCP: []any{"magpie"}}
	if got := wire(s.enteredToolSelection(ctx, db, "picked", pick)); got != `["Bash"] ["magpie"]` {
		t.Errorf("a pick read: %s", got)
	}
	// Read twice is read once (the idle driver reads its send itself).
	once := s.enteredToolSelection(ctx, db, "picked", pickerless())
	if got := wire(s.enteredToolSelection(ctx, db, "picked", once)); got != `["Bash","Read"] []` {
		t.Errorf("read twice: %s", got)
	}
	if got := wire((&Server{Settings: s.Settings}).enteredToolSelection(ctx, db, "picked", pickerless())); got != asSent {
		t.Errorf("no MCP manager: %s", got)
	}
	if got := wire(s.enteredToolSelection(ctx, db, "missing", pickerless())); got != asSent {
		t.Errorf("no thread row: %s", got)
	}
	t.Setenv("ALMA_NODE_ENTERED_PICKERLESS", "1")
	if got := wire(s.enteredToolSelection(ctx, db, "picked", pickerless())); got != asSent {
		t.Errorf("kill switch: %s", got)
	}
}
