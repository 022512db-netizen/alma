package app

// --ui-density-line-height (DENSITY_TOKENS: compact 1.4, comfortable 1.5,
// spacious 1.65): body's line-height and .text-ui-base's, which the user
// bubble's text (MessageContent, Main.tsx) reads. Text with its own
// leading-* (most of the UI) and the assistant's prose (.alma-prose, 1.6)
// keep theirs.

// czDenLH is the density's line-height.
func czDenLH() float32 {
	switch d, _ := polDensity.Load().(string); d {
	case "comfortable":
		return 1.5
	case "spacious":
		return 1.65
	}
	return 1.4
}
