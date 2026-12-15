package api

import (
	"context"
	"net/url"
)

// The agent crew a thread's Task tool delegated work to (AgentCrewPanel's
// GET /api/threads/:id/agent-crew), as shared/lib/agentCrew.ts types it.

// CVCrewTimeline is the agent-crew answer.
type CVCrewTimeline struct {
	Missions []CVCrewMission `json:"missions"`
}

// CVCrewMission is AgentMissionWithTimeline.
type CVCrewMission struct {
	ID            string                `json:"id"`
	ThreadID      string                `json:"threadId"`
	RootMessageID string                `json:"rootMessageId"`
	Title         string                `json:"title"`
	Objective     string                `json:"objective"`
	Status        string                `json:"status"` // running | blocked | completed | failed
	HarnessMode   string                `json:"harnessMode"`
	CurrentPhase  string                `json:"currentPhase"`
	CreatedAt     string                `json:"createdAt"`
	UpdatedAt     string                `json:"updatedAt"`
	Runs          []CVCrewRun           `json:"runs"`
	Handoffs      []CVCrewHandoff       `json:"handoffs"`
	Summary       CVCrewSummary         `json:"summary"`
	Sprints       []CVHarnessSprint     `json:"sprints"`
	Contracts     []CVHarnessContract   `json:"contracts"`
	Evaluations   []CVHarnessEvaluation `json:"evaluations"`
}

// CVCrewSummary is the mission's run counts.
type CVCrewSummary struct {
	TotalRuns     int `json:"totalRuns"`
	CompletedRuns int `json:"completedRuns"`
	FailedRuns    int `json:"failedRuns"`
	ActiveRuns    int `json:"activeRuns"`
}

// CVCrewRun is AgentRunRecord.
type CVCrewRun struct {
	ID                 string `json:"id"`
	MissionID          string `json:"missionId"`
	TaskID             string `json:"taskId"`
	AgentID            string `json:"agentId"`
	AgentName          string `json:"agentName"`
	ParentRunID        string `json:"parentRunId"`
	SpawnedByHandoffID string `json:"spawnedByHandoffId"`
	ExecutionMode      string `json:"executionMode"`
	Model              string `json:"model"`
	Status             string `json:"status"` // queued | running | completed | failed | cancelled
	InputSummary       string `json:"inputSummary"`
	OutputSummary      string `json:"outputSummary"`
	SprintID           string `json:"sprintId"`
	AttemptNumber      int    `json:"attemptNumber"`
	CreatedAt          string `json:"createdAt"`
	UpdatedAt          string `json:"updatedAt"`
}

// CVCrewHandoff is AgentHandoffRecord.
type CVCrewHandoff struct {
	ID          string `json:"id"`
	FromRunID   string `json:"fromRunId"`
	ToAgentID   string `json:"toAgentId"`
	ToAgentName string `json:"toAgentName"`
	ToRunID     string `json:"toRunId"`
	Status      string `json:"status"`
	Packet      struct {
		Goal         string   `json:"goal"`
		Deliverable  string   `json:"deliverable"`
		WriteBack    string   `json:"writeBack"`
		ArtifactRefs []string `json:"artifactRefs"`
	} `json:"packet"`
	ResultSummary string `json:"resultSummary"`
	CreatedAt     string `json:"createdAt"`
	UpdatedAt     string `json:"updatedAt"`
}

// CVHarnessSprint is MissionSprintRecord.
type CVHarnessSprint struct {
	ID           string `json:"id"`
	SprintNumber int    `json:"sprintNumber"`
	Title        string `json:"title"`
	AgentID      string `json:"agentId"`
	Status       string `json:"status"` // pending | active | passed | failed | skipped
}

// CVHarnessContract is SprintContractRecord.
type CVHarnessContract struct {
	SprintID string `json:"sprintId"`
	Status   string `json:"status"` // draft | agreed | superseded
	Criteria []struct {
		ID          string  `json:"id"`
		Description string  `json:"description"`
		Threshold   float64 `json:"threshold"`
	} `json:"criteria"`
}

// CVHarnessEvaluation is SprintEvaluationRecord.
type CVHarnessEvaluation struct {
	ID            string `json:"id"`
	SprintID      string `json:"sprintId"`
	AttemptNumber int    `json:"attemptNumber"`
	Grades        []struct {
		CriterionID string  `json:"criterionId"`
		Passed      bool    `json:"passed"`
		Score       float64 `json:"score"`
		Feedback    string  `json:"feedback"`
	} `json:"grades"`
	OverallPassed   CVCrewBool `json:"overallPassed"`
	FeedbackSummary string     `json:"feedbackSummary"`
}

// CVCrewBool is a JS-truthy flag: the server sends SQLite's 0/1 for
// overallPassed, which the renderer reads as truthy/falsy.
type CVCrewBool bool

// UnmarshalJSON accepts true/false, numbers and null.
func (b *CVCrewBool) UnmarshalJSON(data []byte) error {
	s := string(data)
	*b = CVCrewBool(s != "false" && s != "null" && s != "0" && s != `""`)
	return nil
}

// CVCrew fetches a thread's crew timeline.
func (c *Client) CVCrew(ctx context.Context, threadID string) (*CVCrewTimeline, error) {
	var out CVCrewTimeline
	if err := c.do(ctx, "GET", "/api/threads/"+url.PathEscape(threadID)+"/agent-crew", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CVCrewSubagent is one GET /api/threads/:id/subagent-messages row, as far
// as a crew jump reads it: the run's task and the message hosting its card.
type CVCrewSubagent struct {
	ID               string `json:"id"`
	ParentToolCallID string `json:"parentToolCallId"`
	Metadata         struct {
		SubagentTaskID          string `json:"subagentTaskId"`
		SubagentParentMessageID string `json:"subagentParentMessageId"`
	} `json:"metadata"`
}

// CVCrewSubagents fetches a thread's persisted subagent transcripts.
func (c *Client) CVCrewSubagents(ctx context.Context, threadID string) ([]CVCrewSubagent, error) {
	var out []CVCrewSubagent
	if err := c.do(ctx, "GET", "/api/threads/"+url.PathEscape(threadID)+"/subagent-messages", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}
