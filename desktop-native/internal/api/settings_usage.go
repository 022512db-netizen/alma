package api

import (
	"context"
	"net/http"
	"net/url"
)

// The Usage settings tab's endpoints (usageApiClient.ts): GET
// /api/usage/stats, GET /api/usage/migration-status and POST
// /api/usage/start-migration.

// UsageSummary is the period's totals.
type UsageSummary struct {
	TotalInputTokens      float64 `json:"totalInputTokens"`
	TotalOutputTokens     float64 `json:"totalOutputTokens"`
	TotalCachedTokens     float64 `json:"totalCachedTokens"`     // cache read
	TotalCacheWriteTokens float64 `json:"totalCacheWriteTokens"` // cache write
	TotalReasoningTokens  float64 `json:"totalReasoningTokens"`
	TotalTokens           float64 `json:"totalTokens"`
	TotalCost             float64 `json:"totalCost"`
	MessageCount          float64 `json:"messageCount"`
	// IncludedModelCount is how many models are billed as part of a plan
	// (every token priced at 0), not in TotalCost.
	IncludedModelCount float64 `json:"includedModelCount"`
	// UnknownPricingModelCount is how many models have no unit price
	// anywhere; their tokens are not in TotalCost.
	UnknownPricingModelCount float64 `json:"unknownPricingModelCount"`
}

// UsageByProvider is one provider's share of the period.
type UsageByProvider struct {
	ProviderID       string  `json:"providerId"`
	ProviderName     string  `json:"providerName"`
	ProviderType     string  `json:"providerType"`
	InputTokens      float64 `json:"inputTokens"`
	OutputTokens     float64 `json:"outputTokens"`
	CachedTokens     float64 `json:"cachedTokens"`
	CacheWriteTokens float64 `json:"cacheWriteTokens"`
	ReasoningTokens  float64 `json:"reasoningTokens"`
	TotalTokens      float64 `json:"totalTokens"`
	Cost             float64 `json:"cost"`
	MessageCount     float64 `json:"messageCount"`
	// PricingStatus is "priced", "included" or "unknown".
	PricingStatus string `json:"pricingStatus"`
}

// UsageByModel is one model's share of the period.
type UsageByModel struct {
	ModelID          string  `json:"modelId"`
	ProviderID       string  `json:"providerId"`
	ProviderName     string  `json:"providerName"`
	InputTokens      float64 `json:"inputTokens"`
	OutputTokens     float64 `json:"outputTokens"`
	CachedTokens     float64 `json:"cachedTokens"`
	CacheWriteTokens float64 `json:"cacheWriteTokens"`
	ReasoningTokens  float64 `json:"reasoningTokens"`
	TotalTokens      float64 `json:"totalTokens"`
	Cost             float64 `json:"cost"`
	MessageCount     float64 `json:"messageCount"`
	PricingStatus    string  `json:"pricingStatus"`
}

// UsageByDate is one day of the period.
type UsageByDate struct {
	Date             string  `json:"date"`
	InputTokens      float64 `json:"inputTokens"`
	OutputTokens     float64 `json:"outputTokens"`
	CachedTokens     float64 `json:"cachedTokens"`
	CacheWriteTokens float64 `json:"cacheWriteTokens"`
	ReasoningTokens  float64 `json:"reasoningTokens"`
	TotalTokens      float64 `json:"totalTokens"`
	Cost             float64 `json:"cost"`
	MessageCount     float64 `json:"messageCount"`
}

// UsageActivity is one day of the past year's heatmap: its tokens and
// level 0–4.
type UsageActivity struct {
	Date  string  `json:"date"`
	Count float64 `json:"count"`
	Level int     `json:"level"`
}

// UsageStats is GET /api/usage/stats.
type UsageStats struct {
	Summary    UsageSummary      `json:"summary"`
	ByProvider []UsageByProvider `json:"byProvider"`
	ByModel    []UsageByModel    `json:"byModel"`
	// PricingReady is false while the price list was still loading and
	// every cost is a placeholder $0.
	PricingReady *bool           `json:"pricingReady,omitempty"`
	ByDate       []UsageByDate   `json:"byDate"`
	ActivityData []UsageActivity `json:"activityData"`
}

// UsageStats fetches the usage statistics for period: day, week,
// month, year or all.
func (c *Client) UsageStats(ctx context.Context, period string) (*UsageStats, error) {
	return c.UsageStatsFor(ctx, period, "", "")
}

// UsageStatsFor is UsageStats narrowed to one provider, or to one of its
// models.
func (c *Client) UsageStatsFor(ctx context.Context, period, providerID, modelID string) (*UsageStats, error) {
	path := "/api/usage/stats"
	q := url.Values{}
	if period != "" {
		q.Set("period", period)
	}
	if providerID != "" {
		q.Set("providerId", providerID)
	}
	if modelID != "" {
		q.Set("modelId", modelID)
	}
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var out UsageStats
	if err := c.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UsageMigrationStatus is GET /api/usage/migration-status: the backfill
// of usage records from old messages.
type UsageMigrationStatus struct {
	// Status is pending, running, completed or failed.
	Status      string  `json:"status"`
	Progress    float64 `json:"progress"`
	Total       float64 `json:"total"`
	Percentage  float64 `json:"percentage"`
	StartedAt   string  `json:"startedAt,omitempty"`
	CompletedAt string  `json:"completedAt,omitempty"`
	Error       string  `json:"error,omitempty"`
}

// UsageMigrationStatus fetches the usage migration's state.
func (c *Client) UsageMigrationStatus(ctx context.Context) (*UsageMigrationStatus, error) {
	var out UsageMigrationStatus
	if err := c.do(ctx, http.MethodGet, "/api/usage/migration-status", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// StartUsageMigration is POST /api/usage/start-migration.
func (c *Client) StartUsageMigration(ctx context.Context) error {
	return c.do(ctx, http.MethodPost, "/api/usage/start-migration", nil, nil)
}
