package server

import "testing"

// G351: hostTimeZone names a zone as the child's Intl would (V8 answers
// ICU's canonical id), instead of leaving the renamed ones to Node.
func TestG351NodeZoneNames(t *testing.T) {
	for in, want := range map[string]string{
		"Asia/Kolkata":                   "Asia/Calcutta",
		"Asia/Calcutta":                  "Asia/Calcutta",
		"Europe/Kyiv":                    "Europe/Kiev",
		"Asia/Ho_Chi_Minh":               "Asia/Saigon",
		"Australia/ACT":                  "Australia/Sydney",
		"Asia/Chongqing":                 "Asia/Shanghai",
		"America/Montreal":               "America/Toronto",
		"America/Argentina/Buenos_Aires": "America/Buenos_Aires",
		"America/Argentina/Salta":        "America/Argentina/Salta",
		"America/Port-au-Prince":         "America/Port-au-Prince",
		"Etc/UTC":                        "UTC",
		"Etc/GMT+8":                      "Etc/GMT+8",
		"UTC":                            "UTC",
		"Asia/Shanghai":                  "Asia/Shanghai",
		"US/Pacific":                     "", // another shape: Node's
		":Asia/Tokyo":                    "",
		"Asia/Nowhere":                   "",
		"Etc/GMT+99":                     "",
	} {
		s := &Server{nodeEnv: []string{"TZ=" + in}}
		got, ok := s.hostTimeZone()
		if got != want || ok != (want != "") {
			t.Errorf("%s: %q %v, want %q", in, got, ok, want)
		}
	}
	for z, n := range nodeZoneNames {
		if !nodeZoneShape.MatchString(z) || n == "" || n == z {
			t.Errorf("%s -> %s", z, n)
		}
	}
}
