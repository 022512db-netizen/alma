package server

// herdr P1b: herdr being on the machine no longer wakes Node at a lazy
// boot. Node's HerdrService does nothing with herdr offline (its sweeps,
// pushes, naming and titles all wait for hub.isOnline()) except start an
// installed Herdr Core, so Go wakes Node for that (herdrBootNeed) and
// otherwise watches herdr the way the hub polls it (herdr.Probe: every 2 s,
// every 10 s while neither herdr has a socket) for as long as Node is idle.
// The first answer wakes Node ("herdr online"), whose hub then owns herdr;
// the watcher stops once Node is up, so one of them reads herdr at a time.

import (
	"context"
	"log"
	"os"
	"runtime"
	"time"

	"github.com/yetone/alma/server-go/internal/herdr"
)

// herdrBootKill: herdr on the machine wakes Node at boot again, and Go
// does not watch it.
const herdrBootKill = "ALMA_NODE_GEN_LAZY_HERDRBOOT"

// herdrGOOS is runtime.GOOS for the Windows gate (tests swap it).
var herdrGOOS = runtime.GOOS

// herdrGoWatches: Go watches herdr at a lazy boot (P1b). Not on Windows
// yet: the pipe probe (ipc_windows.go) has only run against fakes, and a
// probe that is wrong there would leave herdr offline for good. Until
// ipc_windows_test.go's TestRealPipes has passed on a real Windows
// machine, Windows keeps the boot wake it had before P1b, as with
// herdrBootKill.
func herdrGoWatches() bool {
	return os.Getenv(herdrBootKill) != "1" && herdrGOOS != "windows"
}

// herdrPoll and herdrIdlePoll are hub.ts POLL_MS and IDLE_POLL_MS.
var herdrPoll, herdrIdlePoll = 2 * time.Second, 10 * time.Second

// herdrProbe reads herdr as a woken Node's hub would.
func (s *Server) herdrProbe(ctx context.Context) *herdr.Probe {
	p := &herdr.Probe{Env: s.nodeGetenv, Home: s.nodeHome(), GOOS: runtime.GOOS}
	if s.nodeGetenv("ALMA_HERDR_SESSION") == "" && runtime.GOOS != "windows" {
		p.Shell = herdr.ReadLoginShell(ctx, s.nodeGetenv("SHELL"), nil).Get
	}
	return p
}

// watchHerdr wakes Node when herdr answers while Node is idle.
func (s *Server) watchHerdr(ctx context.Context) {
	if !herdrGoWatches() || s.nodeHome() == "" {
		return
	}
	p := s.herdrProbe(ctx)
	for s.nodeIdle() {
		r := p.Check()
		if r.Online {
			if s.nodeIdle() {
				log.Printf("[GoLazy] herdr online at %s", r.Where)
				s.need("herdr online")
			}
			return
		}
		d := herdrPoll
		if r.Missing {
			d = herdrIdlePoll
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(d):
		}
	}
}
