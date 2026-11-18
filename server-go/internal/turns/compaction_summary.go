package turns

import (
	"context"
	"log"
	"os"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/internal/compaction"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// go-bridge(compaction) C3: a Go turn makes its mid-turn compaction's
// summary call itself. Node still decides, formats the transcript and
// applies the result (prepareStepCompaction); when compactModelMessages
// reaches the call, /turn/compact answers "summarize" with
// buildSummarizationRequest's arguments, Go streams the request on the
// turn's own provider stack, and a second /turn/compact hands Node the
// summary. ALMA_NODE_COMPACT_SUMMARY=1 (or ALMA_NODE_COMPACT=1) leaves the
// call to Node.

// compactSummarizer is generateSummaryText on the turn's summary model.
type compactSummarizer func(ctx context.Context, req compaction.Request) (string, error)

// summaryRequestTimeoutMs is SUMMARY_REQUEST_TIMEOUT_MS, sent as
// streamSummary's x-alma-timeout-ms (with x-alma-retry-attempts: 0).
const summaryRequestTimeoutMs = "300000"

// compactionSummarizer is nil unless prepare found the summary model to be
// the turn's own DB-provider model (summaryIsTurnModel), which dbModel builds
// as getAIModel does; withUsageTracking's row comes from r.UsageTracking.
func (t *turn) compactionSummarizer(sink SSEDebugSink) compactSummarizer {
	p := t.p
	if !p.CompactSummaryInGo || p.ACP != nil || p.Plugin != nil || t.r.Model == nil || t.r.UsageTracking == nil || t.r.Fetch == nil ||
		os.Getenv("ALMA_NODE_COMPACT_SUMMARY") == "1" || os.Getenv("ALMA_NODE_COMPACT") == "1" {
		return nil
	}
	r := t.r
	return func(ctx context.Context, req compaction.Request) (string, error) {
		m, err := r.Model(p, withSSE(r.Fetch, func() {}, sink))
		if err != nil {
			return "", err
		}
		threadID := p.ThreadID
		return generateSummaryText(ctx, r.UsageTracking(m, "tool", p.ProviderID+":"+p.ModelID, &threadID), req)
	}
}

// streamSummary is context-compactor.ts streamSummary: the text and the
// finish reason of one summariser call.
func streamSummary(ctx context.Context, m provider.LanguageModel, instructions, prompt string) (string, string, error) {
	res := ai.StreamText(ctx, ai.StreamTextOptions{
		Model:         m,
		PromptOptions: ai.PromptOptions{Instructions: ai.InstructionsText(instructions), Prompt: &prompt},
		Headers:       map[string]string{"x-alma-timeout-ms": summaryRequestTimeoutMs, "x-alma-retry-attempts": "0"},
	})
	text, err := res.Text()
	if err != nil {
		return "", "", err
	}
	finish, _ := res.FinishReason()
	return text, finish, nil
}

// generateSummaryText is context-compactor.ts generateSummaryText: one
// retry without the analysis pass when the output limit cut the reply.
func generateSummaryText(ctx context.Context, m provider.LanguageModel, req compaction.Request) (string, error) {
	text, finish, err := streamSummary(ctx, m, req.Instructions, req.Prompt)
	if err != nil {
		return "", err
	}
	first, _ := compaction.ExtractSummaryBody(text)
	if first != "" && finish != "length" {
		return first, nil
	}
	if first != "" {
		log.Printf("[ContextCompactor] Summarizer output was cut off by the model output limit; retrying with a hard length cap")
	} else {
		log.Printf("[ContextCompactor] Summarizer hit its output limit before writing the summary; retrying without the analysis pass")
	}
	retry := compaction.RetryRequest(req)
	text, finish, err = streamSummary(ctx, m, retry.Instructions, retry.Prompt)
	if err != nil {
		return "", err
	}
	second, _ := compaction.ExtractSummaryBody(text)
	if second != "" && finish != "length" {
		return second, nil
	}
	if second != "" {
		log.Printf("[ContextCompactor] Summarizer retry was cut off as well; keeping the partial summary")
		return second, nil
	}
	if first != "" {
		return first, nil
	}
	return compaction.Trim(text), nil
}

// answerSummary makes the call a "summarize" asks for and builds Node's
// answer: the summary, the call's error, or Node (the request has a shape
// Go cannot build as JS does).
func (c *midTurnCompaction) answerSummary(ctx context.Context, resp *nodebridge.TurnCompactResponse) *nodebridge.TurnCompactSummary {
	out := &nodebridge.TurnCompactSummary{ID: resp.SummaryID}
	prev := ""
	if resp.PreviousSummary != nil {
		prev = *resp.PreviousSummary
	}
	req, ok := compaction.SummarizationRequest(resp.FormattedMessages, prev)
	if !ok {
		out.Node = true
		return out
	}
	// streamSummary passes no abortSignal: a stopped turn's summary call
	// runs to its end, as Node's does.
	text, err := c.summarize(context.WithoutCancel(ctx), req)
	if err != nil {
		log.Printf("[AutoCompact:prepareStep] go turn %s: summary call failed: %v", c.turnID, err)
		out.Error = err.Error()
		if out.Error == "" {
			out.Error = "summary call failed"
		}
		return out
	}
	out.Text = &text
	return out
}
