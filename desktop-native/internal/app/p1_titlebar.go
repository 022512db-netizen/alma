package app

// p1TitleBorderInset is the 1px the TitleBar's border-b takes from its
// h-12 content box once showBottomShadow is on (the message list scrolled
// past 10px): Electron's items-center column then centres in 38px, so the
// title / ThreadMetaSummary sit 0.5px higher than at the top. The class
// toggles at once, so the layout shift does not fade with the border.
func (a *App) p1TitleBorderInset() float32 {
	if a.current == "" {
		return 0
	}
	if ts := a.states[a.current]; ts != nil && ts.data != nil && len(ts.data.Messages) > 0 && ts.list.Offset() > 10 {
		return 1
	}
	return 0
}
