package scene

import (
	"image"
	"testing"
)

// alma patch: small marks far from each other stay small damage however
// many they are, and most of a page of rows that all changed is one
// rectangle.
func TestAddRectKeepsSmallMarksSmall(t *testing.T) {
	var marks []image.Rectangle
	for i := range 9 {
		marks = append(marks, image.Rect(40, 100+72*i, 64, 124+72*i))
	}
	marks = append(marks, image.Rect(700, 1500, 860, 1534), image.Rect(1500, 1500, 1548, 1548), image.Rect(1700, 1504, 1760, 1530))
	var damage []image.Rectangle
	for _, m := range marks {
		damage = addRect(damage, m)
	}
	if len(damage) > maxRects {
		t.Errorf("%d rectangles, want %d at most", len(damage), maxRects)
	}
	sum := 0
	for _, d := range damage {
		sum += area(d)
	}
	for _, m := range marks {
		in := false
		for _, d := range damage {
			in = in || m.In(d)
		}
		if !in {
			t.Errorf("%v is in none of %v", m, damage)
		}
	}
	if sum > 40_000 {
		t.Errorf("the damage of 12 marks takes %d pixels: %v", sum, damage)
	}

	damage = nil
	for i := range 40 {
		damage = addRect(damage, image.Rect(600, 60*i, 2000, 60*i+50))
	}
	all := image.Rectangle{}
	for _, d := range damage {
		all = all.Union(d)
	}
	if len(damage) > maxRects || all != image.Rect(600, 0, 2000, 60*39+50) || area(damage[0]) < area(all)/2 {
		t.Errorf("a page of rows changed: %v, want most of it in one rectangle", damage)
	}
}
