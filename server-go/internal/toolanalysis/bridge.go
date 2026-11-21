package toolanalysis

// go-bridge(tool-analysis): the turn's auto tool selection
// (analyzeToolsForMessage in electron/tool-analysis.ts) runs here. Node
// resolves the tool model string and gathers the message, context and MCP
// tools as before; Go builds the model, asks it and picks the tools.
//
// Wire: POST NodeBridgePath answers NDJSON events, in order:
//
//	{"type":"progress","stage":…,"message":…,"selectedTools"?:[…]}
//	{"type":"result","result":ToolAnalysisResult}
//	{"type":"fallback","reason":…}   (Go cannot run it: Node does)
//
// A fallback can follow an analyzing progress (the provider's request was
// one Go does not send); Node then reports its own stages again.

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"

	"github.com/yetone/alma/server-go/internal/embeddings"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/toolgen"
)

// NodeBridgePath is the route Node posts an analysis to.
const NodeBridgePath = "/__alma_go/tool-analysis"

// Env is the variable that tells the Node child Go runs tool analyses;
// ALMA_NODE_TOOL_ANALYSIS=1 keeps them in Node.
const Env = "ALMA_GO_TOOL_ANALYSIS_URL"

// ChildEnv sets Env to url (Go's own address) for the Node child.
func ChildEnv(env []string, url string) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, Env+"=") {
			out = append(out, kv)
		}
	}
	if os.Getenv("ALMA_NODE_TOOL_ANALYSIS") != "1" {
		out = append(out, Env+"="+url)
	}
	return out
}

// Bridge answers Node's analyses.
type Bridge struct {
	Gen *toolgen.Service
	// Relay is chromeRelayManager.isConnected() when Go owns the extension's
	// socket (owned=true); otherwise the request's relayConnected is used.
	Relay func() (connected, owned bool)
	// Darwin is process.platform === 'darwin' (default: this build's GOOS).
	Darwin *bool
	// Generate replaces Generator(Gen) (tests).
	Generate Generate
}

type bridgeRequest struct {
	Message string `json:"message"`
	Context []struct {
		Role string `json:"role"`
		Text string `json:"text"`
	} `json:"context"`
	MCPTools []struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		Description string `json:"description"`
		ServerName  string `json:"serverName"`
	} `json:"mcpTools"`
	Model          string `json:"model"`
	RelayConnected bool   `json:"relayConnected"`
}

// ServeHTTP runs one analysis.
func (b *Bridge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 64<<20))
	if err == nil {
		err = json.Unmarshal(raw, &bridgeRequest{})
	}
	if err != nil {
		http.Error(w, `{"error":"bad tool analysis request"}`, http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.WriteHeader(http.StatusOK)
	fl, _ := w.(http.Flusher)
	b.Run(r.Context(), raw, func(o *jsonx.Object) {
		_, _ = w.Write(append(jsonx.Marshal(o), '\n'))
		if fl != nil {
			fl.Flush()
		}
	})
}

// Run runs one analysis of a request body (bridgeRequest) and emits its
// events (progress…, then result or fallback); ctx's end ends it with no
// result. A bad body is a fallback.
func (b *Bridge) Run(ctx context.Context, raw []byte, emit func(*jsonx.Object)) {
	fallback := func(reason string) {
		o := jsonx.NewObject()
		o.Set("type", "fallback")
		o.Set("reason", reason)
		emit(o)
	}

	var req bridgeRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		fallback("bad request")
		return
	}
	gen := b.Generate
	if gen == nil {
		if b.Gen == nil {
			fallback("off")
			return
		}
		gen = Generator(b.Gen)
	}
	darwin := runtime.GOOS == "darwin"
	if b.Darwin != nil {
		darwin = *b.Darwin
	}
	in := Input{
		Message: req.Message,
		Model:   req.Model,
		Darwin:  darwin,
		Parse:   embeddings.ParseModelString,
		RelayConnected: func() bool {
			if b.Relay != nil {
				if c, owned := b.Relay(); owned {
					return c
				}
			}
			return req.RelayConnected
		},
		Progress: func(stage, message string, selected []string) {
			o := jsonx.NewObject()
			o.Set("type", "progress")
			o.Set("stage", stage)
			o.Set("message", message)
			if selected != nil {
				o.Set("selectedTools", strs(selected))
			}
			emit(o)
		},
	}
	for _, c := range req.Context {
		in.Context = append(in.Context, ContextMessage{Role: c.Role, Text: c.Text})
	}
	for _, t := range req.MCPTools {
		in.MCPTools = append(in.MCPTools, MCPTool{ID: t.ID, Name: t.Name, Description: t.Description, ServerName: t.ServerName})
	}
	// Node's abort (the turn stopped, the 30s pre-turn budget) closes the
	// request; the analysis ends with it.
	res, err := Analyze(ctx, gen, in, isDefer)
	if err != nil {
		fallback(err.Error())
		return
	}
	if ctx.Err() != nil {
		return
	}
	o := jsonx.NewObject()
	o.Set("type", "result")
	o.Set("result", res.JSON())
	emit(o)
}
