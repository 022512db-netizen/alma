package herdr

import "context"

// loadDisplay asks the host whether it has a desktop at all: its
// /api/health says `display: false` on a server nobody is signed in to,
// where Remote Desktop has nothing to show (Discord: Kayphoon). Asked each
// time the host is reached, as someone may have signed in since. An older
// Alma doesn't say, and is taken to have one.
func (s *Store) loadDisplay(ctx context.Context) {
	r, err := s.Backend.Get(ctx, "/api/health")
	if err != nil || !r.OK {
		return
	}
	has, said := jobj(r.JSON)["display"].(bool)
	none := said && !has
	if st := s.State(); st.DisplayAsked && st.NoDisplay == none {
		return
	}
	s.update(func(st *State) { st.DisplayAsked, st.NoDisplay = true, none })
}
