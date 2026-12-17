package bots

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestBotFaceAvatarDefaultsAndExternalStrip(t *testing.T) {
	if !IsFaceAvatar(defaultBotAvatar) || len(defaultBotAvatar) > 16 {
		t.Fatalf("unexpected defaultBotAvatar: %q (len=%d)", defaultBotAvatar, len(defaultBotAvatar))
	}
	for _, tpl := range defaultTemplates {
		if !IsFaceAvatar(tpl.Avatar) || len(tpl.Avatar) > 16 {
			t.Fatalf("template %q invalid avatar %q (len=%d)", tpl.ID, tpl.Avatar, len(tpl.Avatar))
		}
		if !hexColorRE.MatchString(tpl.Color) {
			t.Fatalf("template %q invalid color %q", tpl.ID, tpl.Color)
		}
	}
	for _, seed := range []string{"", "alma", "designer", "developer", "qa-bot", "中文机器人"} {
		tok := DefaultFaceAvatar(seed)
		if !IsFaceAvatar(tok) || len(tok) > 16 {
			t.Fatalf("DefaultFaceAvatar(%q) = %q (len=%d)", seed, tok, len(tok))
		}
	}

	if got := ExternalAvatar(nil); got != "" {
		t.Fatalf("ExternalAvatar(nil) = %q, want empty", got)
	}
	if got := ExternalAvatar(new("")); got != "" {
		t.Fatalf("ExternalAvatar(empty) = %q, want empty", got)
	}
	if got := ExternalAvatar(new("f:cloud:happy")); got != "" {
		t.Fatalf("ExternalAvatar(face) = %q, want empty", got)
	}
	if got := ExternalAvatar(new("🛡️")); got != "🛡️" {
		t.Fatalf("ExternalAvatar(emoji) = %q, want 🛡️", got)
	}

	// truncateUTF8 must never split a multi-byte rune or exceed maxBytes.
	emojis := strings.Repeat("🎨", 12) // 48 bytes
	trunc := truncateUTF8(emojis, 32)
	if len(trunc) > 32 || !utf8.ValidString(trunc) {
		t.Fatalf("truncateUTF8 invalid: len=%d valid=%v", len(trunc), utf8.ValidString(trunc))
	}
	truncOdd := truncateUTF8(emojis, 30)
	if len(truncOdd) != 28 || !utf8.ValidString(truncOdd) {
		t.Fatalf("truncateUTF8(30) = len %d valid=%v, want 28 true", len(truncOdd), utf8.ValidString(truncOdd))
	}
}

func TestBotAvatarCreateDefaultAndOneShotLegacyMigration(t *testing.T) {
	ctx := context.Background()
	db, dir := openTestDB(t)
	if err := EnsureTables(ctx, db); err != nil {
		t.Fatalf("EnsureTables: %v", err)
	}
	now := "2026-12-17T00:00:00Z"
	insert := func(id, slug, name, avatar, color string, isDefault int) {
		t.Helper()
		if _, err := db.ExecContext(ctx, `
			INSERT INTO bots (id, slug, name, avatar, color, description, is_default, soul_path, proactive, enabled, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, '', ?, '', 1, 1, ?, ?)`,
			id, slug, name, avatar, color, isDefault, now, now,
		); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
	}
	insert(DefaultBotID, "alma", "Alma", "✨", "#6366f1", 1)
	insert("b_des", "designer", "Designer", "🎨", "#ec4899", 0)
	insert("b_custom", "painter", "Painter", "🎨", "#10b981", 0)

	reg := NewRegistry(func() *sql.DB { return db }, dir)
	alma, err := reg.EnsureDefaultBot(ctx, "")
	if err != nil {
		t.Fatalf("EnsureDefaultBot: %v", err)
	}
	if alma.Avatar == nil || *alma.Avatar != defaultBotAvatar || alma.Color != defaultBotColor {
		t.Fatalf("alma not migrated: avatar=%v color=%q", alma.Avatar, alma.Color)
	}
	des, err := reg.GetBot(ctx, "b_des")
	if err != nil {
		t.Fatalf("GetBot designer: %v", err)
	}
	if des.Avatar == nil || *des.Avatar != "f:cloud:happy" || des.Color != "#9a6374" {
		t.Fatalf("legacy designer not migrated: avatar=%v color=%q", des.Avatar, des.Color)
	}
	custom, err := reg.GetBot(ctx, "b_custom")
	if err != nil {
		t.Fatalf("GetBot painter: %v", err)
	}
	if custom.Avatar == nil || *custom.Avatar != "🎨" || custom.Color != "#10b981" {
		t.Fatalf("customized bot should be preserved: avatar=%v color=%q", custom.Avatar, custom.Color)
	}

	// CreateBot without avatar gets a deterministic valid `f:` token.
	created, err := reg.CreateBot(ctx, CreateBotInput{Name: "Notes Bot"})
	if err != nil {
		t.Fatalf("CreateBot: %v", err)
	}
	if created.Avatar == nil || !IsFaceAvatar(*created.Avatar) || len(*created.Avatar) > 16 {
		t.Fatalf("created bot avatar = %v, want valid f: token", created.Avatar)
	}

	// If the user explicitly switches Alma back to the legacy pair, a restart
	// (new Registry on the same dir/db) must NOT overwrite it again.
	if _, err := reg.UpdateBot(ctx, DefaultBotID, UpdateBotInput{
		Avatar: new("✨"),
		Color:  new("#6366f1"),
	}); err != nil {
		t.Fatalf("UpdateBot revert: %v", err)
	}
	reg2 := NewRegistry(func() *sql.DB { return db }, dir)
	alma2, err := reg2.EnsureDefaultBot(ctx, "")
	if err != nil {
		t.Fatalf("EnsureDefaultBot after restart: %v", err)
	}
	if alma2.Avatar == nil || *alma2.Avatar != "✨" || alma2.Color != "#6366f1" {
		t.Fatalf("migration re-ran after restart: avatar=%v color=%q", alma2.Avatar, alma2.Color)
	}
}
