//go:build linux

package app

import "testing"

func TestNm1MeteredValue(t *testing.T) {
	for in, want := range map[string]bool{"u 1\n": true, "u 3\n": true, "u 2\n": false, "u 4\n": false, "u 0\n": false, "": false} {
		if got := nm1MeteredValue(in); got != want {
			t.Errorf("%q: %v, want %v", in, got, want)
		}
	}
}
