package app

import (
	"encoding/json"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestMsgAutoSelectionRows: the Context popover says which model picked
// the tools and skills, how long the reply waited, and when it went on
// without a pick (Discord: jujuxia).
func TestMsgAutoSelectionRows(t *testing.T) {
	m := &api.Message{}
	m.Metadata.Extra = map[string]json.RawMessage{
		"autoSelection": json.RawMessage(`{"tools":{"model":"p1:gpt-5-mini","ms":840,"waitMs":2000,"outcome":"picked"},"skills":{"model":"p2:deepseek-flash","ms":2003,"waitMs":2000,"outcome":"timeout"}}`),
	}
	rows := msgAutoSelectionRows(m)
	if len(rows) != 2 {
		t.Fatalf("rows %v", rows)
	}
	if rows[0].label != "Tools" || rows[0].value != "gpt-5-mini · 0.8s" {
		t.Errorf("tools row %+v", rows[0])
	}
	if rows[1].label != "Skills" || rows[1].value != "deepseek-flash · No answer in 2s" {
		t.Errorf("skills row %+v", rows[1])
	}
	m.Metadata.Extra["autoSelection"] = json.RawMessage(`{"skills":{"ms":3000,"waitMs":5000,"outcome":"failed"}}`)
	if rows := msgAutoSelectionRows(m); len(rows) != 1 || rows[0].value != "Failed" {
		t.Errorf("failed row %+v", rows)
	}
	if rows := msgAutoSelectionRows(&api.Message{}); len(rows) != 0 {
		t.Errorf("no metadata: %v", rows)
	}
}
