package app

import "testing"

// A duration reads in the unit of what it rounds to (after T3Code #29377,
// #29395).
func TestDurationsRoundBeforeTheUnit(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	for in, want := range map[float64]string{999.4: "999ms", 999.6: "1.0s", 1500: "1.5s"} {
		if got := msgFmtDur(f(in)); got != want {
			t.Errorf("msgFmtDur(%v) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[float64]string{59_960: "1.0m", 59_900: "59.9s", 999.7: "1.0s", 90_000: "1.5m"} {
		if got := rtkMs(in); got != want {
			t.Errorf("rtkMs(%v) = %q, want %q", in, got, want)
		}
	}
}
