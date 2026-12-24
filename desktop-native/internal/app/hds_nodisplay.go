package app

// A computer with no desktop, a server Alma runs on: Remote Desktop has
// nothing to show there, so its tab, its row and its buttons leave that
// computer out by themselves (Discord: Kayphoon).

const hdsNoDisplayPref = "alma.herdr.noDisplay."

// hdsNoDisplay says whether the computer said it has no desktop. The last
// answer is kept: without it Remote Desktop's tab showed at each launch
// until that computer was reached.
func (a *App) hdsNoDisplay(id string) bool {
	s := &a.rcRoot().hds
	none, kept := s.noDisplay[id]
	if !kept {
		artPrefGet(hdsNoDisplayPref+id, &none)
		if s.noDisplay == nil {
			s.noDisplay = map[string]bool{}
		}
		s.noDisplay[id] = none
	}
	if s.reg == nil {
		return none
	}
	st := s.reg.Running(id)
	if st == nil {
		return none
	}
	if now := st.State(); now.DisplayAsked && now.NoDisplay != none {
		none = now.NoDisplay
		s.noDisplay[id] = none
		artPrefSet(hdsNoDisplayPref+id, none)
	}
	return none
}
