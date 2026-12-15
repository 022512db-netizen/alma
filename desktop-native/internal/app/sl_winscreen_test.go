package app

import (
	"slices"
	"testing"
)

func TestSlwCombo(t *testing.T) {
	cases := []struct {
		in   string
		mods []uint16
		vk   uint16
	}{
		{"return", nil, slwVKReturn},
		{"a", nil, 'A'},
		{"cmd+c", []uint16{slwVKControl}, 'C'},
		{"cmd+shift+z", []uint16{slwVKControl, slwVKShift}, 'Z'},
		{"cmd+tab", []uint16{slwVKMenu}, slwVKTab},
		{"cmd+space", []uint16{slwVKLWin}, 'S'},
		{"cmd+left", nil, slwVKHome},
		{"cmd+shift+right", []uint16{slwVKShift}, slwVKEnd},
		{"cmd+up", []uint16{slwVKControl}, slwVKHome},
		{"opt+left", []uint16{slwVKControl}, slwVKLeft},
		{"alt+delete", []uint16{slwVKControl}, slwVKBack},
		{"ctrl+alt+t", []uint16{slwVKControl, slwVKMenu}, 'T'},
		{"f5", nil, slwVKF1 + 4},
		{"cmd+7", []uint16{slwVKControl}, '7'},
		{"shift+tab", []uint16{slwVKShift}, slwVKTab},
		{"super+space", []uint16{slwVKLWin}, slwVKSpace},
		{"super+return", []uint16{slwVKLWin}, slwVKReturn},
		{"super+w", []uint16{slwVKLWin}, 'W'},
	}
	for _, c := range cases {
		mods, vk, ok := slwCombo(c.in)
		if !ok || vk != c.vk || !slices.Equal(mods, c.mods) {
			t.Errorf("slwCombo(%q) = %v %#x %v, want %v %#x", c.in, mods, vk, ok, c.mods, c.vk)
		}
	}
	for _, bad := range []string{"", "hyper+a", "f25", "nosuchkey"} {
		if _, _, ok := slwCombo(bad); ok {
			t.Errorf("slwCombo(%q) ok, want not", bad)
		}
	}
}

func TestSlwWheel(t *testing.T) {
	var w slwWheel
	// Natural direction: positive dy shows what is above (wheel up, +).
	if v, h := w.step(0, 40); v != 120 || h != 0 {
		t.Fatalf("one notch up = %d %d", v, h)
	}
	if v, h := w.step(30, 0); v != 0 || h != -90 {
		t.Fatalf("dx 30 = %d %d, want 0 -90", v, h)
	}
	// Slow drags add up.
	var s slwWheel
	sum := int32(0)
	for range 10 {
		v, _ := s.step(0, -0.25)
		sum += v
	}
	if sum != -7 {
		t.Fatalf("ten quarter-point steps = %d, want -7", sum)
	}
}

func TestSlwFitFrac(t *testing.T) {
	if w, h := slwFit(3840, 2160, 1280); w != 1280 || h != 720 {
		t.Fatalf("fit = %d×%d", w, h)
	}
	if w, h := slwFit(1024, 768, 1280); w != 1024 || h != 768 {
		t.Fatalf("fit small = %d×%d", w, h)
	}
	if p := slwFrac(-1920, 1920, 1); p != -1 {
		t.Fatalf("right edge = %d, want -1", p)
	}
	if p := slwFrac(100, 200, 0.5); p != 200 {
		t.Fatalf("middle = %d", p)
	}
	if p := slwFrac(0, 100, -3); p != 0 {
		t.Fatalf("clamped = %d", p)
	}
}

func TestSlwTextUnits(t *testing.T) {
	got := slwTextUnits("a\r\nb\t😀")
	want := []int32{'a', -slwVKReturn, 'b', -slwVKTab, 0xD83D, 0xDE00}
	if !slices.Equal(got, want) {
		t.Fatalf("units = %#x, want %#x", got, want)
	}
}
