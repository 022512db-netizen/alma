package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

func TestBotAvatarTokensSVGsAndContrast(t *testing.T) {
	if len(botAvatarShapes) != 12 {
		t.Fatalf("expected 12 shapes, got %d", len(botAvatarShapes))
	}
	if len(botAvatarExprs) != 8 {
		t.Fatalf("expected 8 expressions, got %d", len(botAvatarExprs))
	}
	if len(botAvatarPalette) != 12 {
		t.Fatalf("expected 12 palette colors, got %d", len(botAvatarPalette))
	}

	// All 96 tokens fit in <= 16 ASCII bytes and round-trip cleanly.
	for si, sh := range botAvatarShapes {
		for ei, ex := range botAvatarExprs {
			tok := botAvatarToken(si, ei)
			if len(tok) > 16 {
				t.Fatalf("token %q exceeds 16 bytes (len=%d)", tok, len(tok))
			}
			spec := resolveBotAvatar(&tok, "seed")
			if !spec.isFace() || spec.shapeIdx != si || spec.exprIdx != ei {
				t.Fatalf("round-trip failed for %q (%s/%s): %+v", tok, sh.id, ex.id, spec)
			}
			if spec.token() != tok {
				t.Fatalf("spec.token() = %q, want %q", spec.token(), tok)
			}
		}
	}

	// Empty and unknown f: tokens always resolve to a deterministic geometric face.
	emptySpec := resolveBotAvatar(nil, "alma")
	if !emptySpec.isFace() || emptySpec != resolveBotAvatar(new("   "), "alma") {
		t.Fatalf("empty resolve inconsistent: %+v", emptySpec)
	}
	bogus := "f:bogus:unknown"
	bogusSpec := resolveBotAvatar(&bogus, "alma")
	if !bogusSpec.isFace() || bogusSpec.shapeIdx != emptySpec.shapeIdx || bogusSpec.exprIdx != 0 {
		t.Fatalf("bogus f: token did not fall back safely: %+v", bogusSpec)
	}

	// Custom emoji passes through untouched.
	emoji := "🐱"
	emojiSpec := resolveBotAvatar(&emoji, "alma")
	if emojiSpec.isFace() || emojiSpec.custom != "🐱" {
		t.Fatalf("emoji resolve failed: %+v", emojiSpec)
	}

	// Pre-parsed SVG cache populates all 12 bodies, 12 rims, and 12×9 eyes.
	ensureBotAvatarSVGs()
	for si := range botAvatarShapes {
		if botBodySVGs[si] == nil {
			t.Fatalf("nil body SVG at %d", si)
		}
		if botRimSVGs[si] == nil {
			t.Fatalf("nil rim SVG at %d", si)
		}
		for ei := 0; ei <= botAvatarBlinkIdx; ei++ {
			if botEyeSVGs[si][ei] == nil {
				t.Fatalf("nil eye SVG at [%d][%d]", si, ei)
			}
		}
	}

	// Contrast helpers for ink (#1f1f23) and cream (#eceae4) in light & dark themes.
	ink := ui.Hex("#1f1f23")
	cream := ui.Hex("#eceae4")
	lightP := &theme.Palette{Dark: false, Foreground: ui.RGB(0x18, 0x18, 0x1b)}
	darkP := &theme.Palette{Dark: true, Foreground: ui.RGB(0xfa, 0xfa, 0xfa)}

	if botColorLuminance(botAvatarEyeColor(ink)) <= 0.8 {
		t.Fatalf("ink body should use light eyes, got %+v", botAvatarEyeColor(ink))
	}
	if botColorLuminance(botAvatarEyeColor(cream)) >= 0.25 {
		t.Fatalf("cream body should use dark eyes, got %+v", botAvatarEyeColor(cream))
	}
	if _, ok := botAvatarRimColor(cream, false); !ok {
		t.Fatal("cream should get a rim on light mode")
	}
	if _, ok := botAvatarRimColor(cream, true); ok {
		t.Fatal("cream should not get a rim on dark mode")
	}
	if _, ok := botAvatarRimColor(ink, true); !ok {
		t.Fatal("ink should get a rim on dark mode")
	}
	if _, ok := botAvatarRimColor(ink, false); ok {
		t.Fatal("ink should not get a rim on light mode")
	}
	if got := botReadableAccent(ink, darkP); got == ink {
		t.Fatal("ink accent on dark palette should lift to readable foreground")
	}
	if got := botReadableAccent(cream, lightP); got == cream {
		t.Fatal("cream accent on light palette should drop to readable foreground")
	}
}
