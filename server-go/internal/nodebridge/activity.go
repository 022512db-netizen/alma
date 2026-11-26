package nodebridge

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// ActivityState is go-bridge(activity) B34's answer: the in-memory state
// the activity-recorder read routes branch on.
type ActivityState struct {
	// EnsureError is ensureActivityServices()'s throw ("" when it ran, or
	// was not asked for).
	EnsureError string
	// Store is the ActivityStore exists.
	Store bool
	// Recorder is getStatus() of the recorder service without totalBytes
	// and sessionCount (nil when none exists).
	Recorder *jsonx.Object
}

// ActivityState calls POST /__alma_go/activity/state; ensure runs the
// lazy init first.
func (c *Client) ActivityState(ctx context.Context, ensure bool) (ActivityState, error) {
	req := jsonx.NewObject()
	req.Set("ensure", ensure)
	return c.activityState(ctx, req)
}

// ActivityPrime (G23) is ActivityState with ensure for a Node Go stood in
// for while it was idle: its recorder is built from build (the settings
// section Go built it from) and follows each of follow in turn.
func (c *Client) ActivityPrime(ctx context.Context, build *jsonx.Object, follow []any) (ActivityState, error) {
	if follow == nil {
		follow = []any{}
	}
	p := jsonx.NewObject()
	p.Set("build", build)
	p.Set("follow", follow)
	req := jsonx.NewObject()
	req.Set("ensure", true)
	req.Set("prime", p)
	return c.activityState(ctx, req)
}

func (c *Client) activityState(ctx context.Context, req *jsonx.Object) (ActivityState, error) {
	v, err := c.call(ctx, "/__alma_go/activity/state", req)
	if err != nil {
		return ActivityState{}, err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return ActivityState{}, fmt.Errorf("nodebridge: activity state: bad answer")
	}
	var st ActivityState
	var ok bool
	if st.Store, ok = o.Val("store").(bool); !ok {
		return ActivityState{}, fmt.Errorf("nodebridge: activity state: bad answer")
	}
	switch e := o.Val("ensureError").(type) {
	case nil:
	case string:
		st.EnsureError = e
		if e == "" {
			st.EnsureError = "(empty error)"
		}
	default:
		return ActivityState{}, fmt.Errorf("nodebridge: activity state: bad answer")
	}
	switch r := o.Val("recorder").(type) {
	case nil:
	case *jsonx.Object:
		st.Recorder = r
	default:
		return ActivityState{}, fmt.Errorf("nodebridge: activity state: bad answer")
	}
	return st, nil
}

// ActivityControl calls POST /__alma_go/activity/control (B87a), the
// recorder's native half: op 'update-config' {config} installs a config Go
// merged and normalized; 'start' and 'stop' run the recorder, analyzer and
// embedder; 'permissions' reads Electron's systemPreferences. The answer
// carries ensureError when ensureActivityServices() threw (nothing ran) or
// error when the op itself threw.
func (c *Client) ActivityControl(ctx context.Context, req *jsonx.Object) (*jsonx.Object, error) {
	v, err := c.call(ctx, "/__alma_go/activity/control", req)
	if err != nil {
		return nil, err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return nil, fmt.Errorf("nodebridge: activity control: bad answer")
	}
	return o, nil
}

// ActivityMemoryPush calls POST /__alma_go/activity/memory-push (B87b):
// Node adds an analysed session's memory candidates through memoryService
// and the local embedding model, answering before the work runs. body is
// {sessionId, project, model, candidates: [{type, content, why?}]}, encoded
// the way JSON.stringify would (a cut surrogate pair stays a \udxxx escape).
func (c *Client) ActivityMemoryPush(ctx context.Context, body json.RawMessage) error {
	return c.postBytes(ctx, "/__alma_go/activity/memory-push", body)
}
