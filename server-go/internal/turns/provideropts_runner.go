package turns

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// ProviderOptionsInRunnerEnv tells Node that Go's runner works out a
// Go-driven turn's provider options and effort (request build R3).
const ProviderOptionsInRunnerEnv = "ALMA_GO_TURN_PROVIDER_OPTIONS_IN_RUNNER"

// ProviderOptionsInRunnerEnabled: R3's kill switch is
// ALMA_NODE_GEN_PROVIDER_OPTIONS=1 (and ALMA_NODE_GEN_OWNER /
// ALMA_NODE_GEN_REGISTRY, which keep the whole generation Node's).
func ProviderOptionsInRunnerEnabled() bool {
	return os.Getenv("ALMA_NODE_GEN_PROVIDER_OPTIONS") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}

// ProviderOptionsInRunnerChildEnv sets ProviderOptionsInRunnerEnv=1 when Go
// streams turns and R3 is on.
func ProviderOptionsInRunnerChildEnv(env []string, goTurns bool) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, ProviderOptionsInRunnerEnv+"=") {
			out = append(out, kv)
		}
	}
	if goTurns && ProviderOptionsInRunnerEnabled() {
		out = append(out, ProviderOptionsInRunnerEnv+"=1")
	}
	return out
}

// applyProviderOptionsInGo is prepareTurnRequest's provider-options block for
// a prepare that left it to Go: computeTurnProviderOptions on its inputs,
// logged as buildTurnProviderOptions logs it. It also marks the prepared
// messages for the stateless strip prepare runs right after the block
// (StripStatelessInGo). Node defers only requests Go answers without a
// fallback (turnProviderOptionsGoExact), so an error here is a bad turn_run.
func applyProviderOptionsInGo(p *nodebridge.TurnPrepareResponse) error {
	var req TurnProviderOptionsRequest
	if err := json.Unmarshal(p.ProviderOptionsInGo, &req); err != nil {
		return fmt.Errorf("providerOptionsInGo: %w", err)
	}
	out, err := ComputeProviderOptions(&req)
	if errors.Is(err, errProviderOptionsNode) {
		return errors.New("providerOptionsInGo: a request Node keeps")
	}
	if err != nil {
		return err
	}
	po, _ := out.Get("providerOptions")
	raw, err := jsjson.Marshal(po)
	if err != nil {
		return fmt.Errorf("providerOptionsInGo: %w", err)
	}
	native, _ := out.Get("usesNativeContextManagement")
	logs, _ := out.Get("logs")
	if list, ok := logs.([]any); ok {
		for _, l := range list {
			if o, ok := l.(*jsjson.Object); ok {
				if msg, ok := o.Get("msg"); ok {
					log.Printf("%v", msg)
				}
			}
		}
	}
	p.ProviderOptions = raw
	p.UsesNativeContextManagement = native == true
	p.StripStatelessInGo = true
	p.ProviderOptionsInGo = nil
	log.Printf("[turns] go turn %s: provider options worked out in Go", p.TurnID)
	return nil
}
