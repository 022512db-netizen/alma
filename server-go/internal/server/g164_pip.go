package server

// G164: the PiP stack on Go. The native desktop polls GET /api/pip/state
// and GET /api/pip/frame while it is open; G19b/G23 answered those from an
// empty stack only while Node slept, so once Node was up every poll went
// through it, and a computer-use action (noted to Node over the bridge)
// woke it. The stack (internal/pip) is Go's now: its routes, the
// Computer-Use mirror the actions raise, and its capture pump, against the
// computer-use daemon over a client of Go's own. Node, started with
// ALMA_GO_PIP=1, raises no presentation; ALMA_GO_ROUTES=-pip leaves the
// stack to Node.

import (
	"context"
	"log"
	"os"

	"github.com/yetone/alma/server-go/internal/activity/recorder"
	"github.com/yetone/alma/server-go/internal/iabstate"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/pip"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/store"
)

const pipGoKey = "ALMA_GO_PIP" // told to Node: raise no presentation

// pipGoRegister builds the stack and serves its routes.
func (s *Server) pipGoRegister(r *router.Registry) {
	if !r.Enabled(pip.Group) {
		return
	}
	cu := &recorder.CUDaemon{Helper: s.cuHelperPath, UserData: store.DataDir(), Logf: log.Printf}
	if s.NativePower != nil {
		cu.Grants = s.NativePower.Grants
	}
	s.pipCU = cu
	s.pipStack = pip.New(pip.Options{
		Daemon:    cu,
		TempDir:   os.TempDir(),
		NoBrowser: iabstate.NoBrowser,
		IabPipHost: func(ctx context.Context, action string, req *jsonx.Object) (int, any, bool) {
			if s.Iab == nil || !s.Iab.Connected() {
				return 0, nil, false
			}
			if req == nil {
				req = jsonx.NewObject()
			}
			s.Iab.MapThreadWorkspace(ctx, req, false)
			st, out := s.Iab.Request(ctx, "pip/"+action, req)
			return st, out, true
		},
		Logf:      log.Printf,
		Enabled: func(ctx context.Context) bool {
			if s.Settings == nil {
				return true
			}
			return pip.Enabled(s.Settings.Stored)(ctx)
		},
	})
	s.pipStack.Register(r, pip.Group)
}

// cuActivity is the computer-use driver's note of an action: the Go stack's
// Computer-Use mirror, or Node's when the stack is Node's.
func (s *Server) cuActivity(ctx context.Context, opts *jsonx.Object) error {
	if s.pipStack == nil {
		return s.Bridge.ComputerUseActivity(ctx, opts)
	}
	var a pip.Activity
	if v, ok := opts.Get("threadId"); ok {
		a.ThreadID = v
	}
	if v, ok := opts.Get("bundle"); ok {
		a.Bundle = v
	}
	if v, ok := opts.Get("pid"); ok {
		a.Pid = v
	}
	s.pipStack.NoteActivity(ctx, a)
	return nil
}

// pipClose stops the pump and a daemon the stack started (shutdown).
func (s *Server) pipClose() {
	if s.pipStack != nil {
		s.pipStack.Close()
	}
	if s.pipCU != nil {
		s.pipCU.Close()
	}
	// G227: a daemon the computer-use routes had Go start (no PiP stack);
	// later asks read "Alma is quitting.".
	s.goCU().Close()
}
