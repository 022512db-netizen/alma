package app

// sbDelConfirmPref is "Ask before deleting a chat", on by default. The
// delete confirm's "Don't ask again" turns it off, so the sidebar menu's
// Delete moves the chat to Recently Deleted at once (it can be restored
// for 30 days); Settings → General → Behavior turns it back on
// (Discord: jym).
const sbDelConfirmPref = "alma-confirm-thread-delete"

func sbDelConfirmOn() bool { return artPrefBool(sbDelConfirmPref, true) }

func sbDelConfirmSet(on bool) { artPrefSet(sbDelConfirmPref, on) }
