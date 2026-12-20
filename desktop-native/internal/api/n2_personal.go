package api

import "context"

// Desktop notification routing for the personal agent (origin 3c5d82f4,
// src/services/personalApiClient.ts; extended for Linux D-Bus monitoring).

// N2NotificationApp is one app whose notifications Alma has seen.
type N2NotificationApp struct {
	BundleID string `json:"bundleId"`
	App      string `json:"app"`
	Count    int    `json:"count"`
	LastAt   string `json:"lastAt"`
	// Chats are the chats (a group, or a person) its notifications came
	// from, busiest first, each of which can be switched off on its own.
	Chats []N2NotificationChat `json:"chats,omitempty"`
}

// N2NotificationChat is one chat an app's notifications came from.
type N2NotificationChat struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// N2NotificationInfo is PersonalOverview.notifications: status is off | ok |
// needs_access | dbus_unavailable | unsupported | error.
type N2NotificationInfo struct {
	Status   string              `json:"status"`
	Platform string              `json:"platform,omitempty"`
	Error    string              `json:"error,omitempty"`
	Apps     []N2NotificationApp `json:"apps"`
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
