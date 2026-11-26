package mygo

// ToolbarWindowCornerRadius is the radius macOS rounds a window with a
// toolbar to, in DIPs, for a window whose CornerRadius should match the
// system's: 26 on macOS 26, 16 on macOS 27. It is 0 elsewhere, or when
// AppKit doesn't tell. Call it on the main thread, once the app is ready.
func ToolbarWindowCornerRadius() float64 { return toolbarWindowCornerRadius() }
