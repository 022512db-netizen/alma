//go:build darwin

package text

import "unicode/utf8"

// A paragraph laid out at a width it was not laid out at before keeps its
// typesetter: making one shapes the whole paragraph (font fallback, glyph
// encoding), which costs far more than breaking it into lines, and a pane
// whose width follows a dragged divider lays out every paragraph it shows
// at a new width each frame. With the typesetter kept, a new width only
// breaks lines again (Discord: Sloan, a long chat stuttered while the
// sidebar's divider was dragged; its samples were in
// CTTypesetterCreateWithAttributedString).

// tsKey is what a typesetter is made of: the text, its style and the font
// that style resolved to, its direction and language, and its spans.
type tsKey struct {
	text  string
	style Style
	font  uintptr
	rtl   bool
	lang  string
	spans string
}

// tsEntry is a kept typesetter, owned, the metrics its inline objects'
// delegates read, which live as long as it does, and where its text may
// break.
type tsEntry struct {
	t       uintptr
	metrics *delegateMetrics
	breaks  []bool
}

func (t *tsEntry) release() {
	ct.release(t.t)
	t.metrics.release()
}

// tsCache keeps typesetters in two generations: a lookup moves one into
// the newer, and when the newer is full the older one's are released and
// the newer becomes the older, so those not used for a generation go.
type tsCache struct {
	cur, old map[tsKey]*tsEntry
	runes    int // the newer generation's text, in runes
}

// tsKeep is whether typesetters are kept; off only to measure them.
var tsKeep = true

const (
	tsGenEntries = 512
	tsGenRunes   = 1 << 20
)

func (c *tsCache) get(k tsKey) *tsEntry {
	if t, ok := c.cur[k]; ok {
		return t
	}
	t, ok := c.old[k]
	if !ok {
		return nil
	}
	delete(c.old, k)
	c.add(k, t)
	return t
}

// put keeps t, whose typesetter the cache now owns.
func (c *tsCache) put(k tsKey, t *tsEntry) { c.add(k, t) }

func (c *tsCache) add(k tsKey, t *tsEntry) {
	n := utf8.RuneCountInString(k.text)
	if c.cur == nil {
		c.cur = map[tsKey]*tsEntry{}
	}
	if len(c.cur) >= tsGenEntries || c.runes+n > tsGenRunes {
		c.releaseOld()
		c.old, c.cur, c.runes = c.cur, map[tsKey]*tsEntry{}, 0
	}
	c.cur[k] = t
	c.runes += n
}

func (c *tsCache) releaseOld() {
	for _, t := range c.old {
		t.release()
	}
	c.old = nil
}

// clear releases every typesetter: their fonts are going.
func (c *tsCache) clear() {
	c.releaseOld()
	for _, t := range c.cur {
		t.release()
	}
	c.cur, c.runes = nil, 0
}
