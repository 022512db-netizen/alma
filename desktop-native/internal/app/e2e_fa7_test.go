//go:build e2e

package app

// fa7W3MenuDX/DY move TestE2EW3Retro's right-click from the row's centre
// to the centre of its title text, where the reference's
// getByText('Weekly planning').click({button:'right'}) lands (the menu
// opens at the pointer, so this is what pairs the 4-menu shots).
const (
	fa7W3MenuDX = 64 - (6.5 + 243.0/2)
	fa7W3MenuDY = 2
)
