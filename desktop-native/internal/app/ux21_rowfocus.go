package app

// ux21OpenRow opens a thread from its sidebar row with the caret in its
// composer, as T3Code does (#29179): the row the click landed on kept the
// focus, so the first keys typed went nowhere.
func (a *App) ux21OpenRow(id string) {
	a.ux21OwnMove() // opening it can move rows (ux21_shift.go)
	if a.ux34OpenSide(id) {
		return
	}
	a.navigate(id)
	if a.current == id {
		a.cmp.refFocus = &id // taken by the composer's next frame (composer.go)
	}
}
