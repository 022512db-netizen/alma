package api

import "context"

// RTK command-output compression and Programmatic Tool Calling savings
// (src/services/rtkApiClient.ts).

// RtkSummary is the all-time totals.
type RtkSummary struct {
	TotalCommands     float64 `json:"totalCommands"`
	TotalInputTokens  float64 `json:"totalInputTokens"`
	TotalOutputTokens float64 `json:"totalOutputTokens"`
	TotalSavedTokens  float64 `json:"totalSavedTokens"`
	AvgSavingsPct     float64 `json:"avgSavingsPct"`
	TotalTimeMs       float64 `json:"totalTimeMs"`
	AvgTimeMs         float64 `json:"avgTimeMs"`
}

// RtkDayStats is one day of the last 30.
type RtkDayStats struct {
	Date         string  `json:"date"`
	Commands     float64 `json:"commands"`
	InputTokens  float64 `json:"inputTokens"`
	OutputTokens float64 `json:"outputTokens"`
	SavedTokens  float64 `json:"savedTokens"`
	SavingsPct   float64 `json:"savingsPct"`
	TotalTimeMs  float64 `json:"totalTimeMs"`
}

// RtkCommandStats is one command's totals.
type RtkCommandStats struct {
	Command       string  `json:"command"`
	Count         float64 `json:"count"`
	SavedTokens   float64 `json:"savedTokens"`
	AvgSavingsPct float64 `json:"avgSavingsPct"`
	AvgTimeMs     float64 `json:"avgTimeMs"`
}

// RtkRecentCommand is one recent compressed run.
type RtkRecentCommand struct {
	Timestamp    string  `json:"timestamp"`
	OriginalCmd  string  `json:"originalCmd"`
	RtkCmd       string  `json:"rtkCmd"`
	InputTokens  float64 `json:"inputTokens"`
	OutputTokens float64 `json:"outputTokens"`
	SavedTokens  float64 `json:"savedTokens"`
	SavingsPct   float64 `json:"savingsPct"`
	ExecTimeMs   float64 `json:"execTimeMs"`
}

// RtkStats is GET /api/rtk/stats.
type RtkStats struct {
	Available bool               `json:"available"`
	Summary   RtkSummary         `json:"summary"`
	Daily     []RtkDayStats      `json:"daily"`
	ByCommand []RtkCommandStats  `json:"byCommand"`
	Recent    []RtkRecentCommand `json:"recent"`
}

// PtcStats is GET /api/ptc/stats.
type PtcStats struct {
	Available         bool    `json:"available"`
	TotalRuns         float64 `json:"totalRuns"`
	TotalToolCalls    float64 `json:"totalToolCalls"`
	TotalResultTokens float64 `json:"totalResultTokens"`
	TotalStdoutTokens float64 `json:"totalStdoutTokens"`
	TotalSavedTokens  float64 `json:"totalSavedTokens"`
}

// RtkStats is GET /api/rtk/stats.
func (c *Client) RtkStats(ctx context.Context) (*RtkStats, error) {
	var out RtkStats
	if err := c.do(ctx, "GET", "/api/rtk/stats", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// PtcStats is GET /api/ptc/stats.
func (c *Client) PtcStats(ctx context.Context) (*PtcStats, error) {
	var out PtcStats
	if err := c.do(ctx, "GET", "/api/ptc/stats", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
