package api

import (
	"context"
	"net/http"
)

// HerdrSleep is when the computer puts idle agent chats to sleep: their
// agent quits and the tab stays, and the first input wakes it
// (electron/herdr/sleep.ts). It is the settings of the archive's file
// (electron/herdr/archive.ts ArchiveSettings).
type HerdrSleep struct {
	SleepEnabled bool `json:"sleep_enabled"`
	SleepMinutes int  `json:"sleep_minutes"`
	// Reap: chats Alma opened for a task quit their agent sooner, once
	// the task is over.
	ReapEnabled bool `json:"reap_enabled"`
	ReapMinutes int  `json:"reap_minutes"`
}

// HerdrSleepSettings reads them (GET /api/herdr/archive's settings).
func (c *Client) HerdrSleepSettings(ctx context.Context) (HerdrSleep, error) {
	var out struct {
		Settings HerdrSleep `json:"settings"`
	}
	err := c.do(ctx, http.MethodGet, "/api/herdr/archive", nil, &out)
	return out.Settings, err
}

// SetHerdrSleepSettings changes the fields in change (sleep_enabled,
// sleep_minutes, reap_enabled, reap_minutes) and returns the settings the
// computer keeps.
func (c *Client) SetHerdrSleepSettings(ctx context.Context, change map[string]any) (HerdrSleep, error) {
	var out struct {
		Settings HerdrSleep `json:"settings"`
	}
	err := c.do(ctx, http.MethodPut, "/api/herdr/archive/settings", change, &out)
	return out.Settings, err
}
