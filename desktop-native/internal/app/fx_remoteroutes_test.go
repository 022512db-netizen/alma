package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// TestFxParseRoutes: a road is off only when set to false, and all three
// off reads as the default rather than as no way to reach a computer.
func TestFxParseRoutes(t *testing.T) {
	cases := map[string]herdr.RemoteRoutes{
		`{}`:                               {},
		`{"remoteRoutes":{"lan":true}}`:    {},
		`{"remoteRoutes":{"relay":false}}`: {NoRelay: true},
		`{"remoteRoutes":{"lan":false,"tailnet":false}}`:               {NoLan: true, NoTailnet: true},
		`{"remoteRoutes":{"lan":false,"tailnet":false,"relay":false}}`: {},
		`{"remoteRoutes":{"tailnet":"no"}}`:                            {},
	}
	for in, want := range cases {
		if got := fxParseRoutes([]byte(in)); got != want {
			t.Errorf("%s: %+v, want %+v", in, got, want)
		}
	}
}
