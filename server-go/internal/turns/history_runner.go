package turns

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"strings"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// HistoryInRunnerEnv tells Node that Go's runner converts a Go-driven turn's
// history (request build R4).
const HistoryInRunnerEnv = "ALMA_GO_TURN_HISTORY_IN_RUNNER"

// HistoryInRunnerEnabled: R4's kill switch is ALMA_NODE_GEN_TURN_HISTORY=1
// (and ALMA_NODE_GEN_OWNER / ALMA_NODE_GEN_REGISTRY, which keep the whole
// generation Node's).
func HistoryInRunnerEnabled() bool {
	return os.Getenv("ALMA_NODE_GEN_TURN_HISTORY") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}

// HistoryInRunnerChildEnv sets HistoryInRunnerEnv=1 when Go streams turns
// and R4 is on.
func HistoryInRunnerChildEnv(env []string, goTurns bool) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, HistoryInRunnerEnv+"=") {
			out = append(out, kv)
		}
	}
	if goTurns && HistoryInRunnerEnabled() {
		out = append(out, HistoryInRunnerEnv+"=1")
	}
	return out
}

// historyNodeBridge runs prepare's own conversion of a deferred history
// (POST /__alma_go/turn/history-node).
type historyNodeBridge interface {
	TurnHistoryNode(ctx context.Context, req nodebridge.TurnHistoryNodeRequest) (*nodebridge.TurnHistoryNodeResponse, error)
}

// applyHistoryInGo is prepareTurnRequest's history conversion for a prepare
// that left it to Go (HistoryInGo, turn-history.ts's bridge body): Node
// defers only a history with no file part and no Read image, with the
// activity recorder off, so the conversion is the whole step. A history Go
// does not convert exactly (ConvertHistory's fallbacks), or one that carries
// an image anyway (the relay and the strip are Node's), is converted by
// Node's prepare code through the bridge. p.ModelMessages is the result.
func applyHistoryInGo(ctx context.Context, b Bridge, p *nodebridge.TurnPrepareResponse) error {
	var req TurnHistoryRequest
	if err := json.Unmarshal(p.HistoryInGo, &req); err != nil {
		return errors.New("historyInGo: " + err.Error())
	}
	p.HistoryInGo = nil
	msgs, err := ConvertHistory(&req)
	why := ""
	switch {
	case err != nil:
		why = err.Error()
	case messagesContainImages(msgs):
		why = "images"
	}
	if why == "" {
		raw, err := jsjson.Marshal(msgs)
		if err != nil {
			return errors.New("historyInGo: " + err.Error())
		}
		p.ModelMessages = raw
		n := len(msgs)
		p.HistoryModelCount = &n
		log.Printf("Model messages after conversion: %d messages", n)
		log.Printf("[turns] go turn %s: history converted in Go", p.TurnID)
		return nil
	}
	hb, ok := b.(historyNodeBridge)
	if !ok {
		return errors.New("historyInGo: no Node conversion")
	}
	resp, err := hb.TurnHistoryNode(ctx, nodebridge.TurnHistoryNodeRequest{TurnID: p.TurnID})
	if err != nil {
		return errors.New("historyInGo: " + err.Error())
	}
	var nodeMsgs []ai.ModelMessage
	if err := json.Unmarshal(resp.ModelMessages, &nodeMsgs); err != nil {
		return errors.New("historyInGo: " + err.Error())
	}
	p.ModelMessages = resp.ModelMessages
	n := len(nodeMsgs)
	p.HistoryModelCount = &n
	log.Printf("[turns] go turn %s: history converted by Node (%s)", p.TurnID, why)
	return nil
}
