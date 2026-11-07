package herdr

import (
	"context"
	"fmt"
	"time"
)

// Gd1ProbeWait is REMOTE_LAUNCH_PROBE_MS (electron/main.ts).
var Gd1ProbeWait = 10 * time.Second

// Gd1Probe is probeRemoteHost (electron/main.ts): it proves the host's
// Alma answers /api/health through its pairing link before a window is
// shown for it. A probe that has not settled in Gd1ProbeWait fails with
// withTimeout's "Timed out after Ns".
func (m *RemoteHosts) Gd1Probe(ctx context.Context, link string) error {
	t, err := m.makeTunnel(link, "launch")
	if err != nil {
		return err
	}
	defer t.Close()
	wait := Gd1ProbeWait
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	type result struct {
		status int
		err    error
	}
	ch := make(chan result, 1)
	go func() {
		res, err := t.Fetch(ctx, "GET", "/api/health", nil, nil)
		if err != nil {
			ch <- result{err: err}
			return
		}
		res.Body.Close()
		ch <- result{status: res.Status}
	}()
	select {
	case r := <-ch:
		if r.err != nil {
			if ctx.Err() != nil {
				return gd1TimedOut(wait)
			}
			return r.err
		}
		if r.status < 200 || r.status > 299 {
			return fmt.Errorf("The host answered %d", r.status)
		}
		return nil
	case <-ctx.Done():
		return gd1TimedOut(wait)
	}
}

func gd1TimedOut(d time.Duration) error {
	return fmt.Errorf("Timed out after %ds", int(d.Seconds()+0.5))
}
