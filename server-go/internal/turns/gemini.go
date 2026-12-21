package turns

import (
	"strings"
	"sync"

	"github.com/yetone/alma/server-go/ai"
)

// attemptCompletionTool is the tool Node's prepare injects for Gemini text models.
const attemptCompletionTool = "AttemptCompletion"

// attemptCompletionReminder is streamTurn's reminder text (prepareStep and the retry).
const attemptCompletionReminder = "<system-reminder>You should use tool calls to answer the question. If the task is complete, use the AttemptCompletion tool to present your result.</system-reminder>"

func attemptCompletionReminderMessage() ai.ModelMessage {
	return ai.ModelMessage{Role: "user", Parts: []ai.ModelPart{{Type: "text", Text: attemptCompletionReminder}}}
}

// relayedGeminiContinue is the user turn relayedGeminiUserTurn adds.
const relayedGeminiContinue = "<system-reminder>Continue with the task from the tool results above.</system-reminder>"

// relayedGeminiUserTurn ends a step's messages that end in tool results
// with a user turn. A Gemini model reached through an Anthropic or OpenAI
// format relay loses its function calls' thought signatures on the way, and
// Gemini checks them only inside the current turn: a request that ends in
// tool results (once the AttemptCompletion reminders are spent) is refused
// with 400 "Function call is missing a thought_signature" and the task
// stops (Discord: zhdovelie). A trailing user turn closes the turn, so no
// function call is checked. Not saved: the next step starts from its own
// messages again.
func relayedGeminiUserTurn(msgs []ai.ModelMessage) ([]ai.ModelMessage, bool) {
	if len(msgs) == 0 || msgs[len(msgs)-1].Role != "tool" {
		return msgs, false
	}
	out := append(append(make([]ai.ModelMessage, 0, len(msgs)+1), msgs...),
		ai.ModelMessage{Role: "user", Parts: []ai.ModelPart{{Type: "text", Text: relayedGeminiContinue}}})
	return out, true
}

// completionRecovery is electron/completionRecovery.ts's CompletionRecovery
// plus streamTurn's hasCalledOtherToolsInSession: a prepareStep reminder
// and a stopped-stream retry each have their own budget of 3.
type completionRecovery struct {
	mu          sync.Mutex
	limit       int
	reminders   int
	retries     int
	calledOther bool
}

func newCompletionRecovery(calledOtherInSession bool) *completionRecovery {
	return &completionRecovery{limit: 3, calledOther: calledOtherInSession}
}

// observe updates hasCalledOtherToolsInSession from steps and reports
// whether any of them called AttemptCompletion.
func (c *completionRecovery) observe(steps []*ai.StepResult) (calledOther, calledCompletion bool) {
	other := false
	for _, s := range steps {
		if s == nil {
			continue
		}
		for _, tc := range s.ToolCalls() {
			if tc.ToolName != attemptCompletionTool {
				other = true
			} else {
				calledCompletion = true
			}
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if other {
		c.calledOther = true
	}
	return c.calledOther, calledCompletion
}

func (c *completionRecovery) takeStepReminder() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.reminders >= c.limit {
		return false
	}
	c.reminders++
	return true
}

// shouldRetry is CompletionRecovery.shouldRetry.
func (c *completionRecovery) shouldRetry(aborted bool, finishReason string, calledOther, calledCompletion, hasFinalAnswer bool) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !aborted &&
		finishReason != "error" &&
		finishReason != "content-filter" &&
		calledOther &&
		!calledCompletion &&
		!hasFinalAnswer &&
		c.retries < c.limit
}

func (c *completionRecovery) startRetry() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.retries++
	return c.retries
}

func (c *completionRecovery) retryCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.retries
}

// hasFinalAnswer: the last step stopped with text and no tool calls.
func hasFinalAnswer(last *ai.StepResult) bool {
	return last != nil && last.FinishReason == "stop" && len(last.ToolCalls()) == 0 && strings.TrimSpace(last.Text()) != ""
}
