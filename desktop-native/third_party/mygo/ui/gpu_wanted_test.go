package ui

import "testing"

func TestGPUWanted(t *testing.T) {
	saved := legacyGPUOnce
	t.Cleanup(func() { legacyGPUOnce = saved })
	for _, c := range []struct {
		env, legacy string
		want        bool
	}{
		{"", "", true},
		{"", "legacy Intel GPU Intel Iris Graphics", true},
		{"0", "legacy Intel GPU Intel Iris Graphics", false},
		{"1", "legacy Intel GPU Intel Iris Graphics", true},
		{"on", "legacy Intel GPU Intel Iris Graphics", true},
		{"0", "", false},
		{"false", "", false},
		{"OFF", "", false},
		{"No", "", false},
	} {
		t.Setenv("MYGO_GPU", c.env)
		legacyGPUOnce = func() string { return c.legacy }
		if got := gpuWanted(); got != c.want {
			t.Errorf("MYGO_GPU=%q, legacy %q: gpuWanted() = %v, want %v", c.env, c.legacy, got, c.want)
		}
	}
}
