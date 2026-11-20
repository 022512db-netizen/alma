package remotehosts

import "testing"

// An frp-mapped SSH written "user@host:port" reached ssh as one host name
// (Discord: Malpl3nalnk).
func TestSplitSSHTarget(t *testing.T) {
	for in, want := range map[string]struct {
		target string
		port   int
	}{
		"root@112.17.30.180:6022":     {"root@112.17.30.180", 6022},
		"me@frp-tip.com:20022":        {"me@frp-tip.com", 20022},
		"ssh://me@frp-tip.com:20022/": {"me@frp-tip.com", 20022},
		"me@[2001:db8::1]:2222":       {"me@2001:db8::1", 2222},
		"me@2001:db8::1:22":           {"me@2001:db8::1:22", 0},
		"me@host":                     {"me@host", 0},
		"my-alias":                    {"my-alias", 0},
		"me@host:99999":               {"me@host:99999", 0},
		" ssh://me@host ":             {"me@host", 0},
	} {
		tg, p := splitSSHTarget(in)
		if tg != want.target || p != want.port {
			t.Errorf("splitSSHTarget(%q) = %q, %d; want %q, %d", in, tg, p, want.target, want.port)
		}
	}
}
