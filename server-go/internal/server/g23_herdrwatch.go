package server

// herdr P1b: herdr being on the machine no longer wakes Node at a lazy
// boot. Node's HerdrService does nothing with herdr offline (its sweeps,
// pushes, naming and titles all wait for hub.isOnline()) except start an
// installed Herdr Core; Go watches herdr the way the hub polls it
// (herdr.Probe: every 2 s, every 10 s while neither herdr has a socket)
// for as long as Node is idle. The first answer wakes Node ("herdr
// online"), whose hub then owns herdr; the watcher stops once Node is up,
// so one of them reads herdr at a time.
//
// herdr P1c: the boot's Herdr Core autostart is Go's too (index.ts: an
// installed core that hub.check() finds offline is started, once). From
// the moment Go starts it, a Node that wakes gets ALMA_HERDR_AUTOSTART=0
// (herdrNodeEnv), so the core is started by one of them only; a start
// that failed leaves Node's own boot autostart in place, as Node would
// show its error.

import (
	"context"
	"log"
	"os"
	"runtime"
	"time"

	"github.com/yetone/alma/server-go/internal/herdr"
)

// herdrBootKill: herdr on the machine wakes Node at boot again, and Go
// does not watch it (P1b and P1c off).
const herdrBootKill = "ALMA_NODE_GEN_LAZY_HERDRBOOT"

// herdrCoreKill: an installed Herdr Core wakes Node at boot again, for
// Node to start it (P1c off).
const herdrCoreKill = "ALMA_NODE_GEN_LAZY_HERDRCORE"

// herdrGOOS is runtime.GOOS for the Windows gate (tests swap it).
var herdrGOOS = runtime.GOOS

// herdrGoWatches: Go watches herdr and starts its core at a lazy boot
// (P1b, P1c). Not on Windows yet: the pipe probe (ipc_windows.go) has only
// run against fakes, and a probe that is wrong there would leave herdr
// offline for good. Until ipc_windows_test.go's TestRealPipes has passed on
// a real Windows machine, Windows keeps the boot wake it had before P1b,
// as with herdrBootKill.
func herdrGoWatches() bool {
	return os.Getenv(herdrBootKill) != "1" && herdrGOOS != "windows"
}

// herdrPoll and herdrIdlePoll are hub.ts POLL_MS and IDLE_POLL_MS.
var herdrPoll, herdrIdlePoll = 2 * time.Second, 10 * time.Second

// herdrStartCore runs Herdr Core's start (tests swap the runner).
var herdrStartCore = herdr.StartCore

// herdrProbe reads herdr as a woken Node's hub would.
func (s *Server) herdrProbe(ctx context.Context) *herdr.Probe {
	p := &herdr.Probe{Env: s.nodeGetenv, Home: s.nodeHome(), GOOS: runtime.GOOS}
	if s.nodeGetenv("ALMA_HERDR_SESSION") == "" && runtime.GOOS != "windows" {
		p.Shell = herdr.ReadLoginShell(ctx, s.nodeGetenv("SHELL"), nil).Get
	}
	return p
}

// herdrAutostart is index.ts' `if (this.setup && ALMA_HERDR_AUTOSTART !==
// '0')`: no setup under ALMA_HERDR_SESSION.
func herdrAutostart(env func(string) string) bool {
	return env("ALMA_HERDR_SESSION") == "" && env("ALMA_HERDR_AUTOSTART") != "0"
}

// herdrNodeEnv is added to Node's environment at each start.
func (s *Server) herdrNodeEnv() []string {
	if s.herdrCoreOwned.Load() {
		return append([]string{"ALMA_HERDR_AUTOSTART=0"}, s.herdrGoNodeEnv()...)
	}
	return s.herdrGoNodeEnv() // G136
}

// watchHerdr starts an installed Herdr Core that is offline at boot, and
// wakes Node when herdr answers while Node is idle.
func (s *Server) watchHerdr(ctx context.Context) {
	s.watchHerdrFrom(ctx, os.Getenv(herdrCoreKill) != "1" && herdrAutostart(s.nodeGetenv))
}

// watchHerdrFrom is watchHerdr; start false skips the core's autostart
// (G241: a park's watch, the boot's start already done).
func (s *Server) watchHerdrFrom(ctx context.Context, start bool) {
	if !herdrGoWatches() || s.nodeHome() == "" || s.herdrRT != nil {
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
		if start {
			start = false
			if bin := herdr.CoreBinary(s.nodeGetenv, s.nodeHome(), runtime.GOOS); bin != "" && s.nodeIdle() {
				s.herdrCoreOwned.Store(true)
				log.Printf("[GoLazy] herdr core start: %s", bin)
				if err := herdrStartCore(ctx, bin, s.nodeEnv, runtime.GOOS, nil); err != nil {
					// core-setup.ts track(): "Herdr Core start failed:".
					log.Printf("[GoLazy] herdr core start failed: %v", err)
					s.herdrCoreOwned.Store(false)
				}
				continue
			}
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
