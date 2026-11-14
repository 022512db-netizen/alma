package threads

// go-bridge(turns) B28: the registry's state reaches Node's mirror, and the
// steering queue lives in the registry.
//
// Node numbers every registry-moving frame it sends (gen, steer, claim_end,
// turn_run: seq). After applying one, Go acks it, and after every change —
// an ack, a claim taken or released, a Go turn's end — Go sends the whole
// registry to Node ({op:"genreg", ver, ack, threads}), built and written
// under genMu so the frames arrive in ver order and each is complete as of
// its ack. Node's GoRegistryMirror (generation-registry.ts) keeps the last
// one; when its ack is Node's last seq, Go has applied every change Node
// made, and Node's stop / busy readers compare against it.

import (
	"context"
	"time"

	"github.com/yetone/alma/server-go/internal/genreg"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

type genregFrame struct {
	Type    string                        `json:"type"`
	Op      string                        `json:"op"`
	Ver     uint64                        `json:"ver"`
	Ack     uint64                        `json:"ack"`
	Threads map[string]genreg.ThreadState `json:"threads"`
}

// ack records that Node's frame was applied (TURNS mode, a numbered frame).
func (s *Service) ack(env envelope) {
	if s.ctl == nil || env.Seq == 0 {
		return
	}
	s.ctl.Gen.Ack(env.Seq)
}

// publishGen sends the registry's state to Node's mirror (genreg.OnChange).
func (s *Service) publishGen() {
	if s.ctl == nil {
		return
	}
	s.genMu.Lock()
	defer s.genMu.Unlock()
	st := s.ctl.Gen.State()
	s.genVer++
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// No bridge: the frame is lost; Node's mirror starts over at the next
	// connect (its sync frames are acked again).
	_ = s.Channel.SendUpstream(ctx, jsonx.Marshal(genregFrame{Type: "__alma_go", Op: "genreg", Ver: s.genVer, Ack: st.Ack, Threads: st.Threads}))
}

// onSteer is Node's steering-queue change ({op:"steer"}:
// pendingSteeringMessages.set / delete / clear, a connect's sync).
func (s *Service) onSteer(env envelope) {
	if s.ctl == nil {
		return
	}
	switch env.Action {
	case "set":
		s.ctl.Gen.SteerSetBodies(env.ThreadID, env.IDs, env.Msgs)
	case "delete":
		s.ctl.Gen.SteerDelete(env.ThreadID)
	case "clear":
		s.ctl.Gen.SteerClear()
	case "sync":
		s.ctl.Gen.SteerSyncBodies(env.Queues, env.Bodies)
	}
}
