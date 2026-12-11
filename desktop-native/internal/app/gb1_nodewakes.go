package app

// G342: what still wakes the server's Node child, from every app whose
// analytics are on. The server keeps its recent wakes with their reasons
// cleaned (server-go g342_nodewakes.go); the main app asks the local
// server for new ones two minutes after start and then every fifteen,
// and sends each as server_node_woke {kind, reason, wakeAgeSec}. A
// server without the route (404) is not asked again.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

var (
	gb1WakeClient atomic.Pointer[api.Client] // the local server's (gb1Bind)
	gb1WakeOnce   sync.Once
	gb1WakeFirst  = 2 * time.Minute
	gb1WakeEvery  = 15 * time.Minute
)

// gb1WakeKey keeps the server run and the last wake sent (native local
// storage), so an app that attaches again sends no wake twice.
const gb1WakeKey = "alma-node-wakes-sent"

type gb1WakeSent struct {
	Run string `json:"run"`
	Seq int    `json:"seq"`
}

func gb1WakeLoad() gb1WakeSent {
	var s gb1WakeSent
	if v, ok := cvLocalGet(gb1WakeKey); ok {
		_ = json.Unmarshal([]byte(v), &s)
	}
	return s
}

// gb1PollWakes asks c once and captures the wakes not sent yet. false:
// the server has no such route.
func gb1PollWakes(ctx context.Context, c *api.Client, now time.Time, capture func(event string, props map[string]any)) bool {
	if c == nil {
		return true
	}
	sent := gb1WakeLoad()
	res, err := c.NodeWakes(ctx, sent.Run, sent.Seq)
	var ae *api.Error
	if errors.As(err, &ae) && ae.Status == http.StatusNotFound {
		return false
	}
	if err != nil || res.Run == "" {
		return true
	}
	for _, w := range res.Wakes {
		if res.Run == sent.Run && w.Seq <= sent.Seq {
			continue
		}
		props := map[string]any{"kind": w.Kind, "reason": w.Reason}
		if age := now.Sub(time.UnixMilli(w.At)); w.At > 0 && age >= 0 {
			props["wakeAgeSec"] = int(age / time.Second)
		}
		capture("server_node_woke", props)
	}
	if b, err := json.Marshal(gb1WakeSent{Run: res.Run, Seq: res.Seq}); err == nil {
		cvLocalSet(gb1WakeKey, string(b))
	}
	return true
}

// gb1WakesWanted: analytics exist and are not turned off.
func gb1WakesWanted() bool {
	p := gb1PHGet()
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.consent != gb1Off
}

// gb1WatchWakes starts the poller once (Gb1Start, with analytics).
func gb1WatchWakes() {
	gb1WakeOnce.Do(func() {
		go func() {
			wait := gb1WakeFirst
			for {
				time.Sleep(wait)
				wait = gb1WakeEvery
				if !gb1WakesWanted() {
					continue
				}
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				ok := gb1PollWakes(ctx, gb1WakeClient.Load(), time.Now(), func(event string, props map[string]any) {
					gb1CaptureFrom(nil, event, props, "")
				})
				cancel()
				if !ok {
					return
				}
			}
		}()
	})
}
