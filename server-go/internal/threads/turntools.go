package threads

// Request build R7b2 (PLAN.md "R7b"): a Go turn's tool catalog and tool keys
// come from one turn_tools frame on the bridge socket
// (turnkeys.Service.Frame) instead of two Node→Go HTTP calls. Go answers
//
//	{"type":"__alma_go","op":"turn_tools_done","reqId":"…",
//	 "catalog":{"result":…}|{"fallback":"…"},"keys"?:{…}}

import (
	"context"
	"log"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TurnToolsFunc answers a turn_tools frame's sections (turnkeys.Service.Frame).
type TurnToolsFunc func(ctx context.Context, threadID string, in *jsonx.Object) *jsonx.Object

// onTurnTools answers one turn_tools off the upstream read goroutine.
func (s *Service) onTurnTools(msg []byte) {
	v, err := jsonx.Parse(msg)
	in, ok := jsonx.AsObject(v)
	reqID, _ := in.Val("reqId").(string)
	threadID, _ := in.Val("threadId").(string)
	if err != nil || !ok || reqID == "" || threadID == "" {
		log.Printf("[turn-tools] bad turn_tools frame: %v", err)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), rowInsertTimeout)
		defer cancel()
		frame := jsonx.NewObject()
		frame.Set("type", "__alma_go")
		frame.Set("op", "turn_tools_done")
		frame.Set("reqId", reqID)
		if s.Tools == nil {
			off := jsonx.NewObject()
			off.Set("fallback", "off")
			frame.Set("catalog", off)
		} else {
			out := s.Tools(ctx, threadID, in)
			for _, k := range out.Keys() {
				frame.Set(k, out.Val(k))
			}
		}
		if err := s.Channel.SendUpstream(ctx, jsonx.Marshal(frame)); err != nil {
			log.Printf("[turn-tools] turn_tools_done %s: %v", reqID, err)
		}
	}()
}
