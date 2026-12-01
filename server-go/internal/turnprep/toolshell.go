package turnprep

// G7 (d) step 5, slice 1 (PLAN.md "(d) handoff"): the keys of Node's tool
// shell (electron/go-turn-bridge.ts shellOf, server.ts prepareTurnToolShell)
// for a turn Go composed. A Node-less turn's tool calls wake Node and carry
// them (turns/localbridge.go nodeShell); Node builds the turn's tool set and
// turn context from them once (prepareTurnRequest's tool half) and reuses
// it until the turn's end closes the shell.

import (
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// shellKeys are the composed keys the shell is built from.
var shellKeys = []string{"threadId", "messageStorageId", "providerId", "modelId", "effectiveToolKeys",
	"initialActiveTools", "effectiveSkillIds", "workspacePath", "workspaceHostId", "savedUserMessageId",
	"turnVisionInput", "tools"}

// composeToolShell fills c.P.ToolShell when every key it needs was composed.
func composeToolShell(q *Request, c *Composed) {
	p := c.P
	p.ToolShell = nil
	for _, k := range shellKeys {
		if !c.Owned[k] {
			c.ToolShellWhy = orWhy(c.Not[k], k+" not composed")
			return
		}
	}
	switch {
	case q.ModelWire == nil || q.ModelWire.Model == "":
		c.ToolShellWhy = "no model"
		return
	case q.ToolsFrame == nil:
		c.ToolShellWhy = orWhy(q.ToolsFrameWhy, "no turn_tools inputs (the send's tool keys)")
		return
	case q.SkillsRequired == nil && q.SkillsWhy != "":
		c.ToolShellWhy = q.SkillsWhy
		return
	}
	toolKeys, ok := shellToolKeys(q.ToolsFrame.ToolKeys)
	if !ok {
		c.ToolShellWhy = "the send's tool keys are not a list of strings"
		return
	}
	s := &nodebridge.TurnToolShell{
		ThreadID:           p.ThreadID,
		Model:              q.ModelWire.Model,
		ToolKeys:           toolKeys,
		EffectiveSkillIDs:  nonNil(p.EffectiveSkillIDs),
		SkillRequiredTools: nonNil(q.SkillsRequired),
		EffectiveToolKeys:  nonNil(p.EffectiveToolKeys),
		WorkspacePath:      p.WorkspacePath,
		WorkspaceHostID:    p.WorkspaceHostID,
		Source:             q.Source,
		MessageStorageID:   p.MessageStorageID,
		VisionInput:        p.TurnVisionInput,
	}
	if p.InitialActiveTools != nil {
		s.ActiveTools = append([]string{}, (*p.InitialActiveTools)...)
	}
	if p.SavedUserMessageID != nil {
		s.UserMessageID = *p.SavedUserMessageID
	}
	s.Tools = make([]string, 0, len(p.Tools))
	for _, t := range p.Tools {
		s.Tools = append(s.Tools, t.Name)
	}
	p.ToolShell = s
	c.ToolShellWhy = ""
}

// shellToolKeys is the send's data.tools as the shell's toolKeys (nil:
// absent); ok=false when it is not a list of strings (Node reads only one).
func shellToolKeys(v any) ([]string, bool) {
	if v == nil {
		return nil, true
	}
	arr, isArr := v.([]any)
	if !isArr {
		return nil, false
	}
	out := make([]string, len(arr))
	for i, e := range arr {
		s, isStr := e.(string)
		if !isStr {
			return nil, false
		}
		out[i] = s
	}
	return out, true
}

func nonNil(v []string) []string {
	if v == nil {
		return []string{}
	}
	return append([]string{}, v...)
}
