package heartbeat

// G211: a heartbeat Go holds stays Go's after Node wakes (Owned). Node's
// HeartbeatService does not start (the server tells it
// ALMA_GO_HEARTBEAT=1), so:
//
//   - every tick of Go's timer is a Go tick (G36); its turn goes to Node's
//     handler when Node is up, and its end comes back in Node's broadcast;
//   - the config and status routes answer as while Node is idle, and a PUT
//     saves and restarts Go's timer without Node's op configure;
//   - a tick Go cannot run hands the heartbeat to Node for the rest of the
//     run: op adopt starts Node's service (its socket, no timer of its
//     own), Release gives Node the heartbeat, Start makes the timer Node's,
//     and the tick is sent as a woken one (wakeTick).

import (
	"errors"
	"log"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func (s *Service) owned() bool { return s.Owned != nil && s.Owned() }

// GoRuns: the ticks can be Go's (G36 on, with a DB and a turn).
func (s *Service) GoRuns() bool {
	return s.Go.on() && s.Go.DB != nil && s.Go.StartTurn != nil
}

// putOwned is the PUT of a held heartbeat (s.mu held): Node's
// saveConfig({...config, ...patch}) over the config its start loaded, then
// restart() on Go's timer, HEARTBEAT.md when it runs.
func (s *Service) putOwned(patch any) {
	if s.config == nil {
		if s.config = s.storedConfig(); s.config == nil {
			s.config = defaultConfig()
		}
	}
	s.saveConfig(patch)
	s.stopTimer()
	s.startTimer()
	if s.stopT != nil && s.Go.on() {
		s.Go.ensureHeartbeatMd()
	}
}

// adopt hands a held heartbeat to Node: false leaves the tick undone (Node
// refused, or the heartbeat was no longer Go's).
func (s *Service) adopt() bool {
	b := jsonx.NewObject()
	b.Set("op", "adopt")
	c, cancel := ctx()
	v, err := s.Node(c, b)
	cancel()
	if o, ok := jsonx.AsObject(v); ok && err == nil {
		if e, _ := o.Val("error").(string); e != "" {
			err = errors.New(e)
		}
	}
	if err != nil {
		log.Printf("[Heartbeat] adopt: %v", err)
		return false
	}
	if s.Release == nil || !s.Release() {
		return false
	}
	log.Printf("[Heartbeat] a tick Go cannot run; Node holds the heartbeat now")
	s.Start()
	return true
}
