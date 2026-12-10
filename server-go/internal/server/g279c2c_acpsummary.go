package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/providers"
)

// G279c-2c: a summary model on an ACP provider (the summary model setting,
// or with none the ACP chat's own model) runs on the Go ACP host, each
// summariser call in an agent session of its own (acp-summary-model.ts,
// acphost.SummaryModel). The pre-send summary block carries the agent's
// session config, built as getAIModel's acp case builds it for the
// thread's workspace.

// acpSummaryBlock adds the agent's session config to the pre-send summary
// block sum when its provider is an ACP one; a why when Node keeps it.
func (s *Server) acpSummaryBlock(ctx context.Context, db *sql.DB, threadID string, sum *jsonx.Object) (*jsonx.Object, string) {
	if sum == nil {
		return nil, ""
	}
	prov, _ := jsonx.AsObject(sum.Val("provider"))
	if t, _ := prov.Val("type").(string); t != "acp" {
		return sum, ""
	}
	if why := s.acpSummaryWhy(); why != "" {
		return nil, why
	}
	providerID, _ := sum.Val("providerId").(string)
	modelID, _ := sum.Val("modelId").(string)
	row, err := providers.ByID(ctx, db, providerID)
	if err != nil || row == nil {
		return nil, "no ACP summary provider row"
	}
	ws := turnWorkspace(ctx, db, threadID)
	if ws.Why != "" {
		return nil, "workspace: " + ws.Why
	}
	wsPath := ""
	if ws.Path != nil {
		wsPath = *ws.Path
	}
	cfg, why := s.acpSessionConfig(ctx, db, row, modelID, wsPath)
	if why != "" {
		return nil, "ACP summary model: " + why
	}
	a := nodebridge.TurnACP{Config: *cfg}
	a.AcpCommand, _ = row.Val("acpCommand").(string)
	b, err := json.Marshal(a)
	if err != nil {
		return nil, "ACP summary model: " + err.Error()
	}
	v, err := jsonx.Parse(b)
	if err != nil {
		return nil, "ACP summary model: " + err.Error()
	}
	out := jsonx.NewObject()
	for _, k := range sum.Keys() {
		out.Set(k, sum.Val(k))
	}
	out.Set("acp", v)
	return out, ""
}

// acpSummaryWhy is why an ACP summary model stays Node's ("" when the Go
// host makes its calls).
func (s *Server) acpSummaryWhy() string {
	switch {
	case os.Getenv("ALMA_NODE_ACP_PREPARE") == "1":
		return "ALMA_NODE_ACP_PREPARE=1"
	case s.ACP == nil:
		return "an ACP summary provider (Node owns the agents)"
	}
	return ""
}
