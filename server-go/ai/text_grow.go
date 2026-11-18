package ai

import (
	"strings"
	"unsafe"
)

// textGrower is cur + delta for a text a stream builds one delta at a
// time, at amortized cost: a JS string concat is a rope, a Go one copies
// the whole text, so a reply streamed one word a chunk went quadratic.
// The strings it returns share a strings.Builder's buffer, whose written
// bytes never change, so every earlier snapshot stays intact.
type textGrower struct {
	b    strings.Builder
	last string
}

func (g *textGrower) add(cur, delta string) string {
	if len(cur) != len(g.last) || unsafe.StringData(cur) != unsafe.StringData(g.last) {
		// Not the text this grower produced last: start over from it.
		g.b = strings.Builder{}
		g.b.Grow(len(cur) + len(delta))
		g.b.WriteString(cur)
	}
	g.b.WriteString(delta)
	g.last = g.b.String()
	return g.last
}

// growText appends delta to the text at slot key of growers.
func growText[K comparable](growers *map[K]*textGrower, key K, cur, delta string) string {
	if *growers == nil {
		*growers = map[K]*textGrower{}
	}
	g := (*growers)[key]
	if g == nil {
		g = &textGrower{}
		(*growers)[key] = g
	}
	return g.add(cur, delta)
}
