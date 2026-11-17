package app

// Main.tsx's NEW_CHAT_DRAFT_KEY: the unsent new-chat text survives a
// restart (attachments and references live in the composer's per-key
// state for as long as the window, as Electron's module-level draft).

const n1NewChatDraftKey = "alma.newChat.draft"

// n1NewChatDraftLoad returns the home composer's text, read back from the
// prefs the first time the home composer is built.
func (a *App) n1NewChatDraftLoad(key, text string) string {
	if key != "" {
		return a.uxDraftLoad(key, text)
	}
	if a.n1.draftLoaded {
		return text
	}
	a.n1.draftLoaded = true
	var saved string
	if text == "" && artPrefGet(n1NewChatDraftKey, &saved) && saved != "" {
		a.n1.draftSaved = saved
		return saved
	}
	return text
}

// n1NewChatDraftSave writes the home composer's text when it changed.
// Mid-submit the composer is emptied for the hand-off, so nothing is
// written until the thread exists (or the submit failed and restored it).
func (a *App) n1NewChatDraftSave(key, text string) {
	if key != "" {
		a.uxDraftSave(key, text)
		return
	}
	if !a.n1.draftLoaded || a.cmp.submitting || text == a.n1.draftSaved {
		return
	}
	a.n1.draftSaved = text
	artPrefSet(n1NewChatDraftKey, text)
}

// n1NewChatDraftSent writes what the home composer holds once its text
// became a thread. The save above skips the submit, and the window then
// moves to the new thread, so without this the sent text stayed in the
// prefs and the next New Chat (or launch) came back pre-filled with it.
func (a *App) n1NewChatDraftSent() {
	text := a.draft[""]
	a.n1.draftLoaded = true
	if text == a.n1.draftSaved {
		return
	}
	a.n1.draftSaved = text
	artPrefSet(n1NewChatDraftKey, text)
}
