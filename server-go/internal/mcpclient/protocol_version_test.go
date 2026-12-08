package mcpclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// fakeServer answers initialize the way answer says and records each
// protocolVersion asked for.
type fakeServer struct {
	h       handlers
	answer  func(asked string) (result map[string]any, err map[string]any)
	asked   []string
	version string
}

func (f *fakeServer) start(context.Context) error { return nil }
func (f *fakeServer) setProtocolVersion(v string) { f.version = v }
func (f *fakeServer) close()                      {}
func (f *fakeServer) send(_ context.Context, msg *jsonx.Object) error {
	if msg.Val("method") != "initialize" {
		return nil
	}
	p, _ := jsonx.AsObject(msg.Val("params"))
	asked, _ := p.Val("protocolVersion").(string)
	f.asked = append(f.asked, asked)
	res, e := f.answer(asked)
	out := map[string]any{"jsonrpc": "2.0", "id": msg.Val("id")}
	if e != nil {
		out["error"] = e
	} else {
		out["result"] = res
	}
	v, err := jsonx.Parse([]byte(jsonx.MarshalString(out)))
	if err != nil {
		return err
	}
	o, _ := jsonx.AsObject(v)
	go f.h.onMessage(o)
	return nil
}

func initWith(t *testing.T, answer func(string) (map[string]any, map[string]any)) (*fakeServer, error) {
	t.Helper()
	r := newRPC()
	f := &fakeServer{h: r.handlers(), answer: answer}
	r.t = f
	_, err := r.initialize(context.Background(), 0)
	return f, err
}

func okResult(v string) map[string]any {
	return map[string]any{"protocolVersion": v, "capabilities": map[string]any{}, "serverInfo": map[string]any{"name": "rackpad", "version": "1"}}
}

func TestInitializeTakesAnotherDatedRevision(t *testing.T) {
	f, err := initWith(t, func(string) (map[string]any, map[string]any) { return okResult("2026-06-30"), nil })
	if err != nil {
		t.Fatal(err)
	}
	if f.version != "2026-06-30" {
		t.Errorf("transport version %q", f.version)
	}
}

func TestInitializeRefusesAnUndatedVersion(t *testing.T) {
	_, err := initWith(t, func(string) (map[string]any, map[string]any) { return okResult("v2"), nil })
	if err == nil || err.Error() != "Server's protocol version is not supported: v2" {
		t.Errorf("err = %v", err)
	}
}

func TestInitializeRetriesWithAVersionTheServerLists(t *testing.T) {
	f, err := initWith(t, func(asked string) (map[string]any, map[string]any) {
		if asked != "2025-03-26" {
			return nil, map[string]any{"code": -32602, "message": "Unsupported protocol version", "data": map[string]any{"supported": []any{"2025-03-26"}, "requested": asked}}
		}
		return okResult(asked), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(f.asked, ",") != "2025-11-25,2025-03-26" || f.version != "2025-03-26" {
		t.Errorf("asked %v, version %q", f.asked, f.version)
	}
}

func TestInitializeRetriesOlderVersionsWhenNoneListed(t *testing.T) {
	f, err := initWith(t, func(asked string) (map[string]any, map[string]any) {
		if asked != "2024-11-05" {
			return nil, map[string]any{"code": -32602, "message": "Bad Request: Unsupported protocol version: " + asked}
		}
		return okResult(asked), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(f.asked, ",") != "2025-11-25,2025-06-18,2025-03-26,2024-11-05" {
		t.Errorf("asked %v", f.asked)
	}
}

func TestInitializeDoesNotRetryOtherErrors(t *testing.T) {
	f, err := initWith(t, func(string) (map[string]any, map[string]any) {
		return nil, map[string]any{"code": -32603, "message": "boom"}
	})
	if err == nil || len(f.asked) != 1 {
		t.Errorf("err %v, asked %v", err, f.asked)
	}
}

// A server that refuses our version with an HTTP error status, saying why in
// the body (rackpad: 400 + "Unsupported protocol version", data.supported
// ["2026-07-28"]), is asked again with the version it lists, not walked down
// our own list to 2024-10-07 (Discord: LagunAPaTa).
func TestInitializeReadsRefusalFromHTTPErrorBody(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var msg struct {
			ID     any            `json:"id"`
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		json.NewDecoder(r.Body).Decode(&msg)
		if msg.ID == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		var result any = map[string]any{}
		switch msg.Method {
		case "initialize":
			v, _ := msg.Params["protocolVersion"].(string)
			mu.Lock()
			asked = append(asked, v)
			mu.Unlock()
			if v != "2026-07-28" {
				w.WriteHeader(http.StatusBadRequest)
				json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "error": map[string]any{
					"code": -32022, "message": "Unsupported protocol version: " + v,
					"data": map[string]any{"supported": []any{"2026-07-28"}, "requested": v}}})
				return
			}
			result = map[string]any{"protocolVersion": "2026-07-28", "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "rackpad", "version": "1"}}
		case "tools/list":
			result = map[string]any{"tools": []any{}}
		}
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": result})
	}))
	defer srv.Close()

	m, _, _ := newTestManager(t, `{"mcpServers":{"rackpad":{"url":"`+srv.URL+`/mcp"}}}`)
	m.Initialize(context.Background())
	defer m.StopAll()

	got := jsonx.MarshalString(m.View().Status())
	if !strings.Contains(got, `{"name":"rackpad","initialized":true`) {
		t.Fatalf("rackpad didn't connect: %s", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(asked, ",") != latestProtocolVersion+",2026-07-28" {
		t.Fatalf("asked %v, want %s then 2026-07-28", asked, latestProtocolVersion)
	}
}
