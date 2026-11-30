package herdr

import (
	"encoding/json"
	"reflect"
	"testing"
)

// The host's workspaces message (Hyprland, Sway: Discord, Alex) lands in
// the state as the bar has them; a malformed row is skipped.
func TestScreenLiveWorkspaces(t *testing.T) {
	var msg map[string]any
	if err := json.Unmarshal([]byte(`{"type":"workspaces","workspaces":[
		{"id":"1","name":"1","active":false,"apps":["org.gnome.Nautilus"]},
		{"id":"2","name":"2","active":true,"apps":["chromium","Alacritty"]},
		{"name":"no id"},
		{"id":"name:chat","name":"chat","active":false,"apps":[]}
	]}`), &msg); err != nil {
		t.Fatal(err)
	}
	l := &ScreenLive{}
	l.receive(msg)
	want := []ScreenWorkspace{
		{ID: "1", Name: "1", Apps: []string{"org.gnome.Nautilus"}},
		{ID: "2", Name: "2", Active: true, Apps: []string{"chromium", "Alacritty"}},
		{ID: "name:chat", Name: "chat"},
	}
	if got := l.State().Workspaces; !reflect.DeepEqual(got, want) {
		t.Fatalf("workspaces %+v, want %+v", got, want)
	}
	l.receive(map[string]any{"type": "workspaces", "workspaces": []any{}})
	if got := l.State().Workspaces; len(got) != 0 {
		t.Fatalf("an empty list should clear them, got %+v", got)
	}
}
