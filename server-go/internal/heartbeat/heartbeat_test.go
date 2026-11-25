package heartbeat

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

type fakeSettings struct {
	mu sync.Mutex
	st *jsonx.Object
}

func (f *fakeSettings) Stored(context.Context) (*jsonx.Object, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.st.Clone(), nil
}

func (f *fakeSettings) Mutate(_ context.Context, fn func(*jsonx.Object) error) (*jsonx.Object, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	next := f.st.Clone()
	if err := fn(next); err != nil {
		return nil, err
	}
	f.st = next
	return next, nil
}

type nodeLog struct {
	mu   sync.Mutex
	ops  []string
	last any
}

func (n *nodeLog) count(op string) int {
	n.mu.Lock()
	defer n.mu.Unlock()
	c := 0
	for _, o := range n.ops {
		if o == op {
			c++
		}
	}
	return c
}

func parse(t *testing.T, s string) *jsonx.Object {
	t.Helper()
	v, err := jsonx.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	o, _ := jsonx.AsObject(v)
	return o
}

func newService(t *testing.T, stored string) (*Service, *fakeSettings, *nodeLog) {
	fs := &fakeSettings{st: parse(t, stored)}
	nl := &nodeLog{last: nil}
	s := &Service{
		Settings: fs,
		Node: func(_ context.Context, body any) (any, error) {
			op, _ := body.(*jsonx.Object).Val("op").(string)
			nl.mu.Lock()
			nl.ops = append(nl.ops, op)
			last := nl.last
			nl.mu.Unlock()
			o := jsonx.NewObject()
			if op == "status" {
				o.Set("lastHeartbeat", last)
			}
			return o, nil
		},
		BodyFunc: func(_ *http.Request, body []byte, _ bool) (any, error) { return jsonx.Parse(body) },
	}
	t.Cleanup(s.Stop)
	return s, fs, nl
}

func call(t *testing.T, h func(http.ResponseWriter, *http.Request, []byte, bool) error, method, body string) string {
	t.Helper()
	r := httptest.NewRequest(method, "/api/heartbeat/x", bytes.NewReader([]byte(body)))
	w := httptest.NewRecorder()
	if err := h(w, r, []byte(body), false); err != nil {
		t.Fatal(err)
	}
	out, _ := io.ReadAll(w.Result().Body)
	return string(out)
}

const defaults = `{"enabled":false,"intervalMinutes":30,"activeHoursStart":8,"activeHoursEnd":23,"groupPatrol":{"enabled":true,"cooldownMinutes":30,"quietMinutes":5,"maxGroupsPerTick":3}}`

func TestConfigBeforeAndAfterStart(t *testing.T) {
	s, _, _ := newService(t, `{"heartbeat":{"intervalMinutes":5,"extra":1}}`)
	if got := call(t, s.getConfig, "GET", ""); got != `{"enabled":false}` {
		t.Errorf("before start: %s", got)
	}
	if got := call(t, s.status, "GET", ""); got != `{"running":false,"lastHeartbeat":null,"config":null}` {
		t.Errorf("status before start: %s", got)
	}
	s.Start()
	want := `{"enabled":false,"intervalMinutes":5,"activeHoursStart":8,"activeHoursEnd":23,"groupPatrol":{"enabled":true,"cooldownMinutes":30,"quietMinutes":5,"maxGroupsPerTick":3},"extra":1}`
	if got := call(t, s.getConfig, "GET", ""); got != want {
		t.Errorf("after start: %s", got)
	}
}

func TestStartWithoutStoredConfigUsesDefaults(t *testing.T) {
	for _, stored := range []string{`{}`, `{"heartbeat":null}`, `{"heartbeat":0}`} {
		s, _, _ := newService(t, stored)
		s.Start()
		if got := call(t, s.getConfig, "GET", ""); got != defaults {
			t.Errorf("%s: %s", stored, got)
		}
	}
}

func TestPutSavesMergesAndRestarts(t *testing.T) {
	s, fs, nl := newService(t, `{"other":true}`)
	// PUT before the service exists creates it, as Node's route does.
	got := call(t, s.putConfig, "PUT", `{"activeHoursEnd":22,"groupPatrol":{"enabled":false}}`)
	want := `{"enabled":false,"intervalMinutes":30,"activeHoursStart":8,"activeHoursEnd":22,"groupPatrol":{"enabled":false}}`
	if got != want {
		t.Fatalf("PUT: %s", got)
	}
	if st, _ := fs.Stored(context.Background()); jsonx.MarshalString(st) != `{"other":true,"heartbeat":`+want+`}` {
		t.Fatalf("stored: %s", jsonx.MarshalString(st))
	}
	if nl.count("configure") != 1 {
		t.Fatalf("Node not reconfigured: %v", nl.ops)
	}
	if got := call(t, s.status, "GET", ""); got != `{"running":true,"lastHeartbeat":null,"config":`+want+`}` {
		t.Fatalf("status: %s", got)
	}
	nl.mu.Lock()
	nl.last = "2026-09-12T16:04:27.000Z"
	nl.mu.Unlock()
	if got := call(t, s.status, "GET", ""); got != `{"running":true,"lastHeartbeat":"2026-09-12T16:04:27.000Z","config":`+want+`}` {
		t.Fatalf("status with a heartbeat: %s", got)
	}
}

func TestEnabledTimerTicksThroughNode(t *testing.T) {
	s, _, nl := newService(t, `{"heartbeat":{"enabled":true,"intervalMinutes":0.001}}`)
	s.Start()
	deadline := time.Now().Add(5 * time.Second)
	for nl.count("tick") < 2 {
		if time.Now().After(deadline) {
			t.Fatalf("no ticks")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// Disabling stops it.
	call(t, s.putConfig, "PUT", `{"enabled":false}`)
	time.Sleep(50 * time.Millisecond)
	n := nl.count("tick")
	time.Sleep(200 * time.Millisecond)
	if nl.count("tick") != n {
		t.Fatalf("ticks after disabling")
	}
}

func TestStopForgetsTheService(t *testing.T) {
	s, _, _ := newService(t, `{}`)
	s.Start()
	s.Stop()
	if got := call(t, s.getConfig, "GET", ""); got != `{"enabled":false}` {
		t.Errorf("after stop: %s", got)
	}
}

func TestSpreadLikeJS(t *testing.T) {
	o := jsonx.NewObject()
	spread(o, "ab")
	spread(o, []any{"x"})
	spread(o, 5.0)
	spread(o, nil)
	if got := jsonx.MarshalString(o); got != `{"0":"x","1":"b"}` {
		t.Errorf("spread: %s", got)
	}
}

// TestEnabledIn (G22): the lazy boot need is {...DEFAULT, ...settings.heartbeat}.enabled.
func TestEnabledIn(t *testing.T) {
	for in, want := range map[string]bool{
		`{}`: false, `{"heartbeat":null}`: false, `{"heartbeat":{}}`: false,
		`{"heartbeat":{"enabled":true}}`: true, `{"heartbeat":{"enabled":1}}`: true,
		`{"heartbeat":{"enabled":0}}`: false, `{"heartbeat":"x"}`: false,
		`{"heartbeat":{"intervalMinutes":5}}`: false,
	} {
		v, err := jsonx.Parse([]byte(in))
		if err != nil {
			t.Fatal(err)
		}
		o, _ := jsonx.AsObject(v)
		if got := EnabledIn(o); got != want {
			t.Errorf("%s: %v", in, got)
		}
	}
	if EnabledIn(nil) {
		t.Error("nil settings")
	}
}
