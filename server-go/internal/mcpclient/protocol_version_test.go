package mcpclient

import (
	"context"
	"strings"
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
	_, err := r.initialize(context.Background())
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
