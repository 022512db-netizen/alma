package mobilerelay

import (
	"strings"
	"testing"
	"time"
)

func TestTrafficMeterLogsTheHeaviestStreamsOfABusyMinute(t *testing.T) {
	var lines []string
	m := newTrafficMeter(func(_ string, parts ...string) { lines = append(lines, strings.Join(parts, " ")) })
	now := time.Unix(1000, 0)
	m.now = func() time.Time { return now }

	delta := []byte(`{"type":"message_delta","data":{"deltas":[` + strings.Repeat("x", 1000) + `]}}`)
	for i := 0; i < 600; i++ {
		m.socket("/ws/threads", delta, true)
	}
	m.http("GET", "/api/threads/mwoh3d08gqu0yds1tgw?limit=50", 40*1024)
	m.socket("/ws/screen", make([]byte, 200*1024), false)
	if len(lines) != 0 {
		t.Fatalf("logged inside the window: %v", lines)
	}
	now = now.Add(61 * time.Second)
	m.socket("/ws/threads", []byte(`{"type":"thread_updated"}`), true)
	if len(lines) != 1 {
		t.Fatalf("lines = %v", lines)
	}
	l := lines[0]
	for _, want := range []string{"last 61s", "/ws/threads message_delta", "×600", "/ws/screen 200 KB ×1", "GET /api/threads/:id 40 KB"} {
		if !strings.Contains(l, want) {
			t.Errorf("%q missing from %q", want, l)
		}
	}
	if strings.Index(l, "message_delta") > strings.Index(l, "/ws/screen") {
		t.Errorf("heaviest stream first: %q", l)
	}

	// A quiet minute says nothing.
	now = now.Add(61 * time.Second)
	m.socket("/ws/threads", []byte(`{"type":"thread_updated"}`), true)
	if len(lines) != 1 {
		t.Fatalf("a quiet minute was logged: %v", lines[1:])
	}
}

func TestMessageType(t *testing.T) {
	for in, want := range map[string]string{
		`{"type":"message_delta","data":{}}`: "message_delta",
		`{"data":{},"type":"x"}`:             "",
		`binary`:                             "",
		`{"type":"`:                          "",
	} {
		if got := messageType([]byte(in)); got != want {
			t.Errorf("messageType(%q) = %q, want %q", in, got, want)
		}
	}
	if got := trafficPath("/ws/iab/mwoh3d08gqu0yds1tgw"); got != "/ws/iab/:id" {
		t.Errorf("trafficPath = %q", got)
	}
	if got := trafficPath("/api/settings"); got != "/api/settings" {
		t.Errorf("trafficPath = %q", got)
	}
}

// A nil meter (a responder built without one) counts nothing and does not panic.
func TestNilTrafficMeter(t *testing.T) {
	var m *trafficMeter
	m.socket("/ws/threads", []byte("{}"), true)
	m.http("GET", "/x", 1)
	m.httpReq("GET", "/x")
	m.httpChunk("GET", "/x", 1)
}

func TestTrafficMeterCountsHTTPPerRequestNotPerChunk(t *testing.T) {
	var lines []string
	m := newTrafficMeter(func(_ string, parts ...string) { lines = append(lines, strings.Join(parts, " ")) })
	now := time.Unix(2000, 0)
	m.now = func() time.Time { return now }

	m.httpReq("GET", "/api/threads/abc123def456")
	for i := 0; i < 20; i++ {
		m.httpChunk("GET", "/api/threads/abc123def456", 32*1024)
	}
	now = now.Add(60 * time.Second)
	m.httpReq("GET", "/api/health")
	if len(lines) != 1 {
		t.Fatalf("expected 1 line, got %v", lines)
	}
	if !strings.Contains(lines[0], "GET /api/threads/:id 640 KB ×1") {
		t.Fatalf("expected 640 KB ×1 (per request, not ×20 chunks), got %q", lines[0])
	}
}
