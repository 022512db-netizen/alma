package threads

// Request build R7b3 (PLAN.md "R7b"): a Go turn's prompt body (the base
// prompt, the skills, the guide, the channel text, the project card and the
// references) comes from one turn_prompt frame on the bridge socket instead
// of one Node→Go HTTP call each. Node's prepareTurnRequest sends, where it
// asked for the base prompt,
//
//	{"type":"__alma_go","op":"turn_prompt","reqId":"…","threadId":"…",
//	 "prompt"?:<turn/prompt body>,"skills"?:<turn/skills body>,
//	 "guide"?:<turn/guide body>,"channel"?:<turn/channel body>,
//	 "project"?:<turn/project body>,"refs"?:<turn/refs body>}
//
// and Go answers each section as its route would have:
//
//	{"type":"__alma_go","op":"turn_prompt_done","reqId":"…",
//	 "prompt":{"result":…}|{"fallback":"…"},…}
//
// Node uses a result and runs its own reading on a fallback, as after the
// route. With turn_tools (R7b2) the guide, which reads the catalog's
// ToolSearch, rides in that frame instead.

import (
	"context"
	"log"
	"os"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TurnPromptEnv tells the Node child Go answers turn_prompt (R7b3).
const TurnPromptEnv = "ALMA_GO_TURN_PROMPT_BODY"

// turnPromptTimeout bounds one turn_prompt's answer (Node waits 15 s).
const turnPromptTimeout = 12 * time.Second

// TurnPromptEnabled: R7b3's kill switch is ALMA_NODE_GEN_PROMPT_BODY=1 (and
// ALMA_NODE_GEN_OWNER / ALMA_NODE_GEN_REGISTRY, which keep the whole
// generation Node's).
func TurnPromptEnabled() bool {
	return os.Getenv("ALMA_NODE_GEN_PROMPT_BODY") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}

// TurnPromptChildEnv sets TurnPromptEnv=1 when Go streams turns and R7b3 is on.
func TurnPromptChildEnv(env []string, goTurns bool) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, TurnPromptEnv+"=") {
			out = append(out, kv)
		}
	}
	if goTurns && TurnPromptEnabled() {
		out = append(out, TurnPromptEnv+"=1")
	}
	return out
}

// TurnPromptSections are the sections a turn_prompt may carry, in the order
// Go answers them.
var TurnPromptSections = []string{"prompt", "skills", "guide", "channel", "project", "refs"}

// onTurnPrompt answers one turn_prompt off the upstream read goroutine.
func (s *Service) onTurnPrompt(msg []byte) {
	v, err := jsonx.Parse(msg)
	in, ok := jsonx.AsObject(v)
	reqID, _ := in.Val("reqId").(string)
	threadID, _ := in.Val("threadId").(string)
	if err != nil || !ok || reqID == "" || threadID == "" {
		log.Printf("[turn-prompt] bad turn_prompt frame: %v", err)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), turnPromptTimeout)
		defer cancel()
		frame := jsonx.NewObject()
		frame.Set("type", "__alma_go")
		frame.Set("op", "turn_prompt_done")
		frame.Set("reqId", reqID)
		if s.Prompt == nil {
			for _, k := range TurnPromptSections {
				if in.Val(k) != nil {
					off := jsonx.NewObject()
					off.Set("fallback", "off")
					frame.Set(k, off)
				}
			}
		} else {
			out := s.Prompt(ctx, threadID, in)
			for _, k := range out.Keys() {
				frame.Set(k, out.Val(k))
			}
		}
		if err := s.Channel.SendUpstream(ctx, jsonx.Marshal(frame)); err != nil {
			log.Printf("[turn-prompt] turn_prompt_done %s: %v", reqID, err)
		}
	}()
}
