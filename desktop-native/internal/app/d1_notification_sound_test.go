package app

import "testing"

// The notification chime follows general.notificationSound, on unless
// saved off.
func TestD1NotificationSoundEnabled(t *testing.T) {
	cases := []struct {
		tree map[string]any
		want bool
	}{
		{nil, true},
		{map[string]any{"general": map[string]any{}}, true},
		{map[string]any{"general": map[string]any{"notificationSound": true}}, true},
		{map[string]any{"general": map[string]any{"notificationSound": false}}, false},
	}
	for i, tc := range cases {
		a := &App{settingsTree: tc.tree}
		if got := a.d1NotificationSoundEnabled(); got != tc.want {
			t.Errorf("case %d: got %v, want %v", i, got, tc.want)
		}
	}
}

func TestD1ChatNotificationsEnabled(t *testing.T) {
	cases := []struct {
		tree map[string]any
		want bool
	}{
		{nil, true},
		{map[string]any{"general": map[string]any{}}, true},
		{map[string]any{"general": map[string]any{"chatNotifications": true}}, true},
		{map[string]any{"general": map[string]any{"chatNotifications": false}}, false},
	}
	for i, tc := range cases {
		a := &App{settingsTree: tc.tree}
		if got := a.d1ChatNotificationsEnabled(); got != tc.want {
			t.Errorf("case %d: got %v, want %v", i, got, tc.want)
		}
	}
}
