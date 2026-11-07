package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestAzBpgMargins(t *testing.T) {
	m := &api.Message{Message: api.UIMessage{Parts: []api.Part{
		{Type: "step-start"},
		{Type: "tool-pieChart"},
		{Type: "tool-barChart"},
		{Type: "text", Text: "Here you go."},
		{Type: "tool-widgetRenderer"},
	}}}
	p := m.Message.Parts
	for i, want := range [][2]float32{1: {0, -6.5}, 2: {-9.75, -6.5}, 4: {0, 0}} {
		if i == 0 || i == 3 {
			continue
		}
		top, bottom := azBpgMargins(m, &p[i])
		if top != want[0] || bottom != want[1] {
			t.Errorf("part %d: margins %v %v, want %v", i, top, bottom, want)
		}
	}
}
