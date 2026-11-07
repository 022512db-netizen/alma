package platform

// VibrancyRegion is the part of a window's content its material shows in,
// in DIPs from the content's top-left corner. Whole is the whole window,
// as it is until one is set.
type VibrancyRegion struct {
	Whole               bool
	X, Y, Width, Height float64
	// Radius rounds the region's corners; Opacity fades the material.
	Radius, Opacity float64
}

// VibrancyRegioner is a window that can cut its material to a region
// (macOS). Others show it over the whole window or not at all.
type VibrancyRegioner interface {
	SetVibrancyRegion(r VibrancyRegion)
}
