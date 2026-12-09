package server

// G143: the personal agent's herdr readers with herdr on Go. Node's herdr
// service does not run then (registerHerdrRoutes returns early), so its
// herdrAvailable() said no and followedHerdrChats() none: the main
// conversation was told herdr was off, its Bash never sent coding work to
// herdr, and the running-tasks list stayed empty. Go answers from its
// runtime, as index.ts does from the service.

import (
	"context"
	"log"

	"github.com/yetone/alma/server-go/internal/herdr"
)

// herdrGoAvailable is herdrAvailable() (electron/herdr/index.ts) where
// herdr runs on Go; ok is false where it does not.
func (s *Server) herdrGoAvailable(ctx context.Context) (available, ok bool) {
	rt := s.herdrRT
	if rt == nil {
		return false, false
	}
	// Settings → General → Use Herdr off (service.herdrWanted()).
	if !herdrEnabledStored(ctx, s.DB()) {
		return false, true
	}
	if rt.Hub != nil && rt.Hub.Online() {
		return true, true
	}
	// A core that failed to start last time: the work is done here instead.
	return herdrSetupReady(rt.Setup), true
}

// herdrSetupReady is !!setup?.binary() && !setup.state().error.
func herdrSetupReady(setup herdr.MigrationSetup) bool {
	return setup != nil && setup.Binary() != "" && setup.State().Error == ""
}

// herdrGoChats is followedHerdrChats() where herdr runs on Go; ok is false
// where it does not.
func (s *Server) herdrGoChats(context.Context) ([]any, bool) {
	rt := s.herdrRT
	if rt == nil {
		return nil, false
	}
	out := []any{}
	chats, err := rt.Followed()
	if err != nil {
		log.Printf("[herdr] listing followed chats failed: %v", err)
		return out, true
	}
	for _, c := range chats {
		out = append(out, c)
	}
	return out, true
}
