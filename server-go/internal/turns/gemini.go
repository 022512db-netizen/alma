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
