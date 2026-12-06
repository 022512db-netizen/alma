package app

// hdsCloseConfirmPref is "Ask before closing an agent tab", on by default.
// The close confirm's "Don't ask again" turns it off, so the tab menu's
// Close tab closes at once; Settings → General turns it back on
// (Discord: jym). Closing a workspace always asks: it takes every tab.
const hdsCloseConfirmPref = "alma-confirm-herdr-tab-close"

func hdsCloseConfirmOn() bool { return artPrefBool(hdsCloseConfirmPref, true) }

func hdsCloseConfirmSet(on bool) { artPrefSet(hdsCloseConfirmPref, on) }
