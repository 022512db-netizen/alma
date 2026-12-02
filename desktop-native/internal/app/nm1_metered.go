package app

// nm1Metered: whether the network this computer is on now is one the user
// pays for by the byte or asked to go easy on: macOS's Low Data Mode or
// an expensive link (a phone's hotspot, cellular), Windows's metered
// connection, NetworkManager's metered device. Updates found in the
// background wait there for a network that isn't, and the cache pre-warm
// with them; the user's own Download still downloads (X: @Orz_C). It may
// block for a moment, so it is asked off the UI thread.
func nm1Metered() bool { return nm1MeteredNow() }
