package app

// sxCardPad is [data-slot='card']'s padding: var(--ui-density-card-padding)
// (DENSITY_TOKENS, rem = 13px). sCard is measured at compact (1.25rem =
// swCardPad); comfortable and spacious widen it.
func sxCardPad() float32 {
	d, _ := polDensity.Load().(string)
	switch d {
	case "comfortable":
		return 1.5 * 13
	case "spacious":
		return 1.75 * 13
	}
	return swCardPad
}
