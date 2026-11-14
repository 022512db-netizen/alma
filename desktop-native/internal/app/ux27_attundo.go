package app

import "github.com/egoist/mygo/ui"

// An attachment taken out of the composer with its × comes back with ⌘Z,
// as a chip deleted from T3Code's editor does (composerContextUndo.ts):
// to the place it had, its Appshot context with it. The text's own undo
// goes first: ⌘Z restores an attachment only while the box's text is as
// it was when the attachment was taken out, so undoing the typing since
// leads back to it.

type ux27Removed struct {
	key  string
	at   *cmpAtt
	idx  int
	ctx  *asCtx
	text string
}

const ux27UndoMax = 20

// ux27RemoveAtt is the chip's ×: cmpRemoveAtt, remembered for ⌘Z.
func (a *App) ux27RemoveAtt(key string, at *cmpAtt) {
	idx := -1
	for i, x := range a.cmp.atts[key] {
		if x == at {
			idx = i
		}
	}
	if idx < 0 || at.uploading {
		a.cmpRemoveAtt(key, at.id)
		return
	}
	r := ux27Removed{key: key, at: at, idx: idx, text: a.draft[key]}
	if a.as != nil && at.filePath != "" {
		r.ctx = a.as.ctxs[at.filePath]
	}
	a.cmp.attUndo = append(a.cmp.attUndo, r)
	if n := len(a.cmp.attUndo); n > ux27UndoMax {
		a.cmp.attUndo = a.cmp.attUndo[n-ux27UndoMax:]
	}
	a.cmpRemoveAtt(key, at.id)
}

// ux27UndoKey takes ⌘Z (Ctrl+Z off the Mac) in the composer of key when
// its last removed attachment can come back; text is the box's text.
func (a *App) ux27UndoKey(key string, k ui.TextKey, text string) bool {
	if k.Key != ui.KeyZ || k.Mods != ui.Cmd {
		return false
	}
	return a.ux27Restore(key, text)
}

// ux27Restore puts back key's last removed attachment while text is what
// the box held when it was removed.
func (a *App) ux27Restore(key, text string) bool {
	l := a.cmp.attUndo
	for i := len(l) - 1; i >= 0; i-- {
		r := l[i]
		if r.key != key {
			continue
		}
		if r.text != text {
			return false
		}
		a.cmp.attUndo = append(l[:i:i], l[i+1:]...)
		list := a.cmp.atts[key]
		idx := min(r.idx, len(list))
		a.cmp.atts[key] = append(list[:idx:idx], append([]*cmpAtt{r.at}, list[idx:]...)...)
		if r.ctx != nil && a.as != nil {
			if a.as.ctxs == nil {
				a.as.ctxs = map[string]*asCtx{}
			}
			a.as.ctxs[r.at.filePath] = r.ctx
		}
		a.update(func() {})
		return true
	}
	return false
}

// ux27Forget drops key's removed attachments: once its message is sent
// they are no longer the draft's.
func (a *App) ux27Forget(key string) {
	l := a.cmp.attUndo[:0]
	for _, r := range a.cmp.attUndo {
		if r.key != key {
			l = append(l, r)
		}
	}
	a.cmp.attUndo = l
}

// cmpHasUndo reports whether key has a removed attachment ⌘Z could bring
// back, so that ⌘Z stays the Edit menu's otherwise.
func (a *App) cmpHasUndo(key string) bool {
	for _, r := range a.cmp.attUndo {
		if r.key == key {
			return true
		}
	}
	return false
}
