package darwin

// ToolbarWindowCornerRadius is the radius AppKit rounds a titled window
// with a toolbar to on this macOS, in points, or 0 when AppKit doesn't
// tell (no -_cornerRadius). macOS 26 gives such a window 26 and a window
// with only a title bar 16; macOS 27 gives both 16. A window that rounds
// its own content (WindowOptions.CornerRadius) asks here to match the
// system's windows. The window is deferred and never shown: the window
// server never sees it. Call it on the main thread.
func ToolbarWindowCornerRadius() float64 {
	var r float64
	withPool(func() {
		style := uint(styleTitled | styleClosable | styleMiniaturizable | styleResizable | styleFullSizeContentView)
		win := msgInitWindow(send(class("NSWindow"), "alloc"), sel("initWithContentRect:styleMask:backing:defer:"),
			NSRect{Size: NSSize{400, 300}}, style, nsBackingStoreBuffered, true)
		if win == 0 {
			return
		}
		send(win, "setReleasedWhenClosed:", 0)
		tb := send(send(class("NSToolbar"), "alloc"), "initWithIdentifier:", uintptr(nsString("mygo.cornerprobe")))
		send(win, "setToolbar:", uintptr(tb))
		release(tb)
		if respondsTo(win, "_cornerRadius") {
			r = msgFloat(win, sel("_cornerRadius"))
		}
		release(win)
	})
	return r
}
