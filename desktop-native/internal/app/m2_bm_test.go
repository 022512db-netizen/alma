package app

import (
	"testing"
	"time"
)

// TestM2BmRender renders a flowchart through the bundled beautiful-mermaid
// and checks the size Electron's SVG has (237.69×462.885).
func TestM2BmRender(t *testing.T) {
	code := "graph TD\n  A[Start] --> B{Is it?}\n  B -->|Yes| C[OK]\n  C --> D[Rethink]\n  D --> B\n  B -->|No| E[End]\n"
	e := m2BmRequest(code, false, nil)
	select {
	case <-e.done:
	case <-time.After(20 * time.Second):
		t.Fatal("render timed out")
	}
	if e.doc == nil {
		t.Fatal("no SVG", m2BmErr)
	}
	if e.doc.w < 237.6 || e.doc.w > 237.7 || e.doc.h < 462.8 || e.doc.h > 462.9 {
		t.Fatalf("size %v×%v", e.doc.w, e.doc.h)
	}
	if d := e.diagram(merColors{}); d == nil {
		t.Fatal("no diagram")
	}
}
