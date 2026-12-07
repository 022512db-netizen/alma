//go:build windows

package secdesk

import (
	"encoding/binary"
	"testing"
)

func TestPasswordKeysAndEncode(t *testing.T) {
	// ASCII + BMP CJK + non-BMP emoji (UTF-16 surrogate pair).
	pw := "aB1密码🔑"
	keys := passwordKeys(pw)
	// Ctrl down, A down, A up, Ctrl up (4) + Backspace down/up (2) + 7 UTF-16 code units × 2 (14) = 20.
	if len(keys) != 20 {
		t.Fatalf("passwordKeys len = %d, want 20", len(keys))
	}
	if keys[0] != (key{vk: vkControl}) || keys[1] != (key{vk: 'A'}) || keys[2] != (key{vk: 'A', up: true}) || keys[3] != (key{vk: vkControl, up: true}) {
		t.Fatalf("unexpected Ctrl+A prefix: %+v", keys[:4])
	}
	if keys[4] != (key{vk: vkBack}) || keys[5] != (key{vk: vkBack, up: true}) {
		t.Fatalf("unexpected Backspace clear: %+v", keys[4:6])
	}
	// Surrogate pair for U+1F511: 0xD83D 0xDD11.
	if keys[16] != (key{unit: 0xD83D, uni: true}) || keys[17] != (key{unit: 0xD83D, uni: true, up: true}) ||
		keys[18] != (key{unit: 0xDD11, uni: true}) || keys[19] != (key{unit: 0xDD11, uni: true, up: true}) {
		t.Fatalf("unexpected surrogate pair encoding: %+v", keys[16:])
	}

	raw := encodeKeys(keys)
	if len(raw) != len(keys)*InputSize {
		t.Fatalf("encodeKeys len = %d, want %d", len(raw), len(keys)*InputSize)
	}
	// First entry: Ctrl down (INPUT_KEYBOARD=1, vk=vkControl, flags=0).
	if typ := binary.LittleEndian.Uint32(raw[0:]); typ != 1 {
		t.Fatalf("entry 0 type = %d, want 1", typ)
	}
	if vk := binary.LittleEndian.Uint16(raw[8:]); vk != vkControl {
		t.Fatalf("entry 0 vk = %#x, want %#x", vk, vkControl)
	}
	if fl := binary.LittleEndian.Uint32(raw[12:]); fl != 0 {
		t.Fatalf("entry 0 flags = %#x, want 0", fl)
	}
	// Last entry: 0xDD11 unicode keyup.
	last := raw[19*InputSize:]
	if scan := binary.LittleEndian.Uint16(last[10:]); scan != 0xDD11 {
		t.Fatalf("last entry scan = %#x, want 0xDD11", scan)
	}
	if fl := binary.LittleEndian.Uint32(last[12:]); fl != keyUni|keyUp {
		t.Fatalf("last entry flags = %#x, want %#x", fl, keyUni|keyUp)
	}
}
