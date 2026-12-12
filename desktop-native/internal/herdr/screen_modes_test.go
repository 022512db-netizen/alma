package herdr

import (
	"encoding/json"
	"testing"
)

func TestParseModes(t *testing.T) {
	var msg map[string]any
	_ = json.Unmarshal([]byte(`{"type":"display_modes","displayId":3,"modes":[
		{"width":960,"height":600,"pixelWidth":1920,"pixelHeight":1200,"hidpi":true,"current":true},
		{"width":0,"height":600},
		"x",
		{"width":1920,"height":1200,"pixelWidth":1920,"pixelHeight":1200,"hidpi":false}]}`), &msg)
	got := parseModes(msg["modes"])
	want := []ScreenMode{
		{Width: 960, Height: 600, PixelWidth: 1920, PixelHeight: 1200, HiDPI: true, Current: true},
		{Width: 1920, Height: 1200, PixelWidth: 1920, PixelHeight: 1200},
	}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("%+v", got)
	}

	l := &ScreenLive{}
	l.receive(msg)
	if st := l.st; st.ModesDisplay != 3 || len(st.Modes) != 2 {
		t.Fatalf("%+v", st)
	}
	// A status that can't change them clears them.
	l.receive(map[string]any{"type": "status", "bound": false, "displayId": 3.0})
	if st := l.st; st.Modes != nil || st.ModesDisplay != 0 {
		t.Fatalf("%+v", st)
	}
}
