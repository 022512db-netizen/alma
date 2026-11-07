package api

import "context"

// Mac notification routing for the personal agent (origin 3c5d82f4,
// src/services/personalApiClient.ts).

// N2NotificationApp is one app whose notifications Alma has seen.
type N2NotificationApp struct {
	BundleID string `json:"bundleId"`
	App      string `json:"app"`
	Count    int    `json:"count"`
	LastAt   string `json:"lastAt"`
}

// N2NotificationInfo is PersonalOverview.notifications: status is off | ok |
// needs_access | unsupported | error.
type N2NotificationInfo struct {
	Status string              `json:"status"`
	Apps   []N2NotificationApp `json:"apps"`
}

// N2PersonalNotificationAccessURL is the System Settings pane the server's
// POST /api/personal/notifications/open-access opens with Electron's shell;
// the native app opens it itself (the headless sidecar has no shell).
const N2PersonalNotificationAccessURL = "x-apple.systempreferences:com.apple.preference.security?Privacy_AllFiles"

// PersonalCheckNotifications is checkNotifications(): the server polls
// Notification Center once more and answers with the overview (null when the
// personal agent is not running).
func (c *Client) PersonalCheckNotifications(ctx context.Context) (*D6PersonalOverview, error) {
	var out *D6PersonalOverview
	if err := c.do(ctx, "POST", "/api/personal/notifications/check", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}
