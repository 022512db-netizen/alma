package turns

// go-bridge(turnthoughtsig): a Go-driven Gemini image-output turn's dummy
// thought signatures are injected here instead of in prepareTurnRequest
// (server.ts injectThoughtSignaturesForGemini, from Node 5616f1f81). With
// ALMA_GO_TURN_THOUGHT_SIGNATURES=1 in Node's env (unless
// ALMA_NODE_TURN_THOUGHT_SIGNATURES=1) a goDriven prepare leaves them out
// and sends thoughtSignaturesInGo; the runner injects them after the
// prompt-cache markers, as prepare did. A prepare Node ends up running
// injects them at streamTurn's start.

import (
	"os"
	"strings"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

const ThoughtSignaturesEnv = "ALMA_GO_TURN_THOUGHT_SIGNATURES"

// dummyThoughtSignature is DUMMY_THOUGHT_SIGNATURE.
const dummyThoughtSignature = "context_engineering_is_the_way_to_go"

// ThoughtSignaturesChildEnv tells the Node child Go injects the signatures;
// ALMA_NODE_TURN_THOUGHT_SIGNATURES=1 keeps them in Node.
func ThoughtSignaturesChildEnv(env []string) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, ThoughtSignaturesEnv+"=") {
			out = append(out, kv)
		}
	}
	if os.Getenv("ALMA_NODE_TURN_THOUGHT_SIGNATURES") != "1" {
		out = append(out, ThoughtSignaturesEnv+"=1")
	}
	return out
}

// injectThoughtSignaturesForGemini gives every text, image and file part of
// a user or assistant message with array content
// providerOptions.google.thoughtSignature, unless it already has a truthy
// one. In place.
func injectThoughtSignaturesForGemini(msgs []ai.ModelMessage) []ai.ModelMessage {
	for i := range msgs {
		m := &msgs[i]
		if (m.Role != "user" && m.Role != "assistant") || m.Parts == nil {
			continue
		}
		for j := range m.Parts {
			p := &m.Parts[j]
			if p.Type != "text" && p.Type != "image" && p.Type != "file" {
				continue
			}
			google := p.ProviderOptions["google"]
			if google != nil {
				if v, _ := google.Get("thoughtSignature"); jsonx.Truthy(v) {
					continue
				}
			}
			po := make(provider.ProviderOptions, len(p.ProviderOptions)+1)
			for k, v := range p.ProviderOptions {
				po[k] = v
			}
			var g *jsjson.Object
			if google != nil {
				g = google.Clone()
			} else {
				g = jsjson.NewObject()
			}
			g.Set("thoughtSignature", dummyThoughtSignature)
			po["google"] = g
			p.ProviderOptions = po
		}
	}
	return msgs
}
