package text

import "testing"

func TestTakeSlowest(t *testing.T) {
	s := Shared()
	s.TakeSlowest()
	before := s.Typeset()
	s.Layout(Params{Text: "one\ntwo\nthree slow-layout test", Style: Style{Size: 13}, Width: 400})
	sl := s.TakeSlowest()
	if sl.Runes < 20 || sl.Lines != 3 || sl.Took <= 0 {
		t.Fatalf("slowest = %+v, want about 30 runes in 3 lines", sl)
	}
	if s.Typeset() <= before {
		t.Fatal("typeset time did not grow")
	}
	if sl := s.TakeSlowest(); sl.Took != 0 {
		t.Fatalf("slowest not forgotten: %+v", sl)
	}
}
