package app

import "testing"

// The rail's hover card reads a turn as its bubble does: hidden blocks
// out, a quote's passage and a mention's label in (after T3Code #38250).
func TestTimelinePreviewHidesHiddenBlocks(t *testing.T) {
	in := "<system-reminder>The user is on macOS.</system-reminder>\n<quote>The cache misses on a cold start.</quote>\n" +
		"Where do @[README.md](alma://file/readme) and [math.ts](src/math.ts) cover this?\n" +
		"<picked-element selector=\"#a\">div#a</picked-element>"
	want := "The cache misses on a cold start. Where do @README.md and math.ts cover this?"
	if got := rgTlPreview(in, 400); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}
