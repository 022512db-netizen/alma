package app

import "testing"

// The card's context window is the model's Context Window override: set,
// replaced and removed without touching the model's other options
// (Discord: xiaoyumuxi).
func TestCVWindowOverride(t *testing.T) {
	models := []map[string]any{
		{"id": "sonnet"},
		{"id": "opus", "capabilityOverrides": map[string]any{"vision": true}},
	}
	got := cvWithOverride(models, "opus", 200_000)
	if n := cvModelOverride(got[1]); n != 200_000 {
		t.Fatalf("set: %d", n)
	}
	if v := got[1]["capabilityOverrides"].(map[string]any)["vision"]; v != true {
		t.Fatalf("vision lost: %v", got[1])
	}
	if _, ok := models[1]["capabilityOverrides"].(map[string]any)["contextWindow"]; ok {
		t.Fatal("the input was changed")
	}
	got = cvWithOverride(got, "opus", 0)
	if n := cvModelOverride(got[1]); n != 0 {
		t.Fatalf("auto: %d", n)
	}
	if v := got[1]["capabilityOverrides"].(map[string]any)["vision"]; v != true {
		t.Fatalf("auto dropped vision: %v", got[1])
	}
	got = cvWithOverride(models[:1], "haiku", 400_000)
	if len(got) != 2 || provMID(got[1]) != "haiku" || cvModelOverride(got[1]) != 400_000 || got[1]["isManual"] != true {
		t.Fatalf("missing model: %v", got)
	}
	if got = cvWithOverride([]map[string]any{{"id": "x", "capabilityOverrides": map[string]any{"contextWindow": 1e6}}}, "x", 0); got[0]["capabilityOverrides"] != nil {
		t.Fatalf("empty overrides kept: %v", got[0])
	}
	for n, want := range map[int]string{200_000: "200K", 1_000_000: "1M", 265_000: "265K", 400_000: "400K"} {
		if l := cvWinLabel(n); l != want {
			t.Fatalf("label %d = %q, want %q", n, l, want)
		}
	}
	if pid, mid, ok := cvSplitModel("cc:claude-opus-4:1m"); !ok || pid != "cc" || mid != "claude-opus-4:1m" {
		t.Fatalf("split %q %q", pid, mid)
	}
}

// A typed window: K and M suffixes, separators, the range (Discord:
// xiaoyumuxi).
func TestCVParseWindow(t *testing.T) {
	for s, want := range map[string]int{"300K": 300_000, "300k": 300_000, " 1.5M ": 1_500_000, "256000": 256_000, "256,000": 256_000, "128_000": 128_000, "2m": 2_000_000} {
		if n, ok := cvParseWindow(s); !ok || n != want {
			t.Errorf("%q = %d %v, want %d", s, n, ok, want)
		}
	}
	for _, s := range []string{"", "abc", "0", "-5K", "500", "20M", "1.5.0K", "K"} {
		if n, ok := cvParseWindow(s); ok {
			t.Errorf("%q took %d", s, n)
		}
	}
}
