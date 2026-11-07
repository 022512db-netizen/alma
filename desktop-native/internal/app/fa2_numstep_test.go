package app

import (
	"math"
	"testing"
)

func TestFa2StepValue(t *testing.T) {
	inf := math.Inf(1)
	cases := []struct {
		text         string
		lo, hi, step float64
		any          bool
		dir          int
		want         float64
		ok           bool
	}{
		{"", -inf, inf, 1, false, 1, 1, true},
		{"", -inf, inf, 1, false, -1, -1, true},
		{"", 0, inf, 1, false, 1, 1, true},
		{"", 0, inf, 1, false, -1, 0, true},
		{"", 1, inf, 1, false, 1, 1, true},
		{"", 1, inf, 1, false, -1, 1, true},
		{"", 3000, inf, 1, false, 1, 3000, true},
		{"37", 0, 3600, 10, false, 1, 40, true},
		{"37", 0, 3600, 10, false, -1, 30, true},
		{"40", 0, 3600, 10, false, 1, 50, true},
		{"3.5", -inf, inf, 1, false, 1, 4, true},
		{"3.5", -inf, inf, 1, false, -1, 3, true},
		{"3.5", 0, inf, 1, true, 1, 4.5, true},
		{"0.1", 0, inf, 1, true, -1, 0, true},
		{"3600", 0, 3600, 10, false, 1, 3600, false},
		{"0", 0, 3600, 10, false, -1, 0, false},
		{"5000", 0, 3600, 10, false, -1, 3600, true},
		{"5000", 0, 3600, 10, false, 1, 5000, false},
		{"-4", 0, 3600, 10, false, 1, 0, true},
		{"3595", 0, 3600, 10, false, 1, 3600, true},
		{"2048", 1, 65535, 1, false, 1, 2049, true},
		{"abc", -inf, inf, 1, false, 1, 1, true},
	}
	for _, c := range cases {
		got, ok := fa2StepValue(c.text, c.lo, c.hi, c.step, c.any, c.dir)
		if got != c.want || ok != c.ok {
			t.Errorf("%q [%v,%v] step %v any %v dir %d = %v,%v want %v,%v", c.text, c.lo, c.hi, c.step, c.any, c.dir, got, ok, c.want, c.ok)
		}
	}
}
