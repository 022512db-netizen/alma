package turnprep

import "github.com/yetone/alma/server-go/internal/jsonx"

// G7 (d) step 5, group 4: the guide body a tagged turn_tools frame carries
// (turnGuideGoBody(guideRequest()), electron/turn-guide.ts; Node base
// 0.4.1425), so a frame Go builds alone has every section. In the tools
// frame the catalog is not in yet (selectedTools is undefined, so
// toolSearch is false; Go reads it off its catalog answer) and the turn is
// not ACP's (toolsInGoFrame). G279c: an ACP turn's guide rides in its
// turn_prompt frame instead, acp true and no ToolSearch (its tools are the
// agent's).

// GuideInputs are the body's inputs. On: Node's process has the guide's
// route (ALMA_GO_TURN_GUIDE_URL); without it the frame has no guide.
type GuideInputs struct {
	On bool
	// NowMs is the turn clock (Node's, borrowed).
	NowMs any
	// SentAtZone is userMessageMetadata.sentAtTimeZone (nil: absent);
	// HostZone is Intl's resolved zone ("" unknown).
	SentAtZone any
	HostZone   string
	// Artifacts is the thread row's enableArtifacts, truthy.
	Artifacts bool
	// Workspace is turn.workspacePath (turnWorkspace).
	Workspace *WorkspaceInputs
	// ACP is provider?.type === 'acp'.
	ACP bool
	// Isolated is thread.metadata.isolated === true (skip cross-session time clues).
	Isolated bool
}

// GuideBody builds the tools frame's guide body.
func GuideBody(in *GuideInputs, why string) Body {
	if why != "" {
		return Body{Why: why}
	}
	if in == nil || !in.On {
		return Body{Absent: true}
	}
	// sourceZone ?? Intl's zone: sourceZone is the metadata's when a string.
	zone, isStr := in.SentAtZone.(string)
	if !isStr {
		if in.HostZone == "" {
			return Body{Why: "the host's time zone is unknown"}
		}
		zone = in.HostZone
	}
	if in.Workspace == nil || in.Workspace.Why != "" {
		w := "no workspace read"
		if in.Workspace != nil {
			w = in.Workspace.Why
		}
		return Body{Why: "workspace: " + w}
	}
	ws := ""
	if in.Workspace.Path != nil {
		ws = *in.Workspace.Path // workspacePath || ''
	}
	o := jsonx.NewObject()
	o.Set("nowMs", in.NowMs)
	o.Set("timeZone", zone)
	o.Set("toolSearch", false)
	o.Set("acp", in.ACP)
	o.Set("artifacts", in.Artifacts)
	o.Set("workspacePath", ws)
	if in.Isolated {
		o.Set("isolated", true)
	}
	return Body{Value: o}
}
