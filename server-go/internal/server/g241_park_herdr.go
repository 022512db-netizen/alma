package server

// G241: a park watches herdr again. herdr P1b's watcher reads herdr while
// Node is idle and wakes Node when it answers ("herdr online"), and it
// ends once Node is up, whose hub then owns herdr. A park leaves herdr
// with neither, so the watcher starts again as at an idle boot, without
// the boot's Herdr Core autostart (done once per run: Go's, or the woken
// Node's). Use Herdr off, herdr on Go (G136) or Windows (no Go watch yet):
// nothing, as at boot.
//
// Kill switch ALMA_NODE_PARK_REARM=1 (G237, via parkIdle).

import "context"

// parkHerdr is parkIdle's herdr part.
func (s *Server) parkHerdr(ctx context.Context) {
	db := s.DB()
	if db == nil || !herdrGoWatches() || s.herdrRT != nil || !herdrEnabledStored(ctx, db) {
		return
	}
	go s.watchHerdrFrom(ctx, false)
}
