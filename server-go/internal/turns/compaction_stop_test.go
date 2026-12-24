package turns

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/compaction"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// A stop during a mid-turn compaction ends the summary call and closes
// the compaction, frees the thread for the next message and leaves its
// auto-compaction on (Discord: tangcuyu).
func TestStopEndsAMidTurnCompaction(t *testing.T) {
	tt, _, hub, _ := nodeLessCompactTurn(t, nil)
	c := tt.newCompaction(nil, nil)
	calls := 0
	c.summarize = func(ctx context.Context, _ compaction.Request) (string, error) {
		calls++
		go tt.abort()
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(5 * time.Second):
			return "## late", nil
		}
	}
	thrash := ""
	c.onThrash = func(phase string, _ float64) { thrash = phase }
	c.startCall()
	out, _ := c.step(tt.ctx, overWindowStep(3), longToolLoop(), []string{"Bash", "Grep"}, func() {})
	if out != nil || calls != 1 {
		t.Fatalf("applied %v after %d summary calls", out != nil, calls)
	}
	if got := strings.Join(hub.types, ","); !strings.HasSuffix(got, "context_compaction_started,context_compacted") {
		t.Fatalf("broadcasts %s", got)
	}
	if c.state.Suspended || thrash != "" {
		t.Fatalf("the stop suspended auto-compaction (%v, %q)", c.state.Suspended, thrash)
	}
	release, _, ok := TryAcquireThreadCompaction("th")
	if !ok {
		t.Fatal("the thread's compaction lock is still held")
	}
	release()
}

const g281TooLong = "prompt is too long: 250000 tokens > 200000 maximum"

// A stop during the token-limit recovery's compaction: closed, and neither
// a retry nor an error follows.
func TestStopEndsTheTokenLimitCompaction(t *testing.T) {
	rig := g281Turn(t, `{"enabled":true,"keepRecentMessages":4}`)
	rig.tr.r.NodeSummary = func(ctx context.Context, _, _, _, _, _ string) (string, error) {
		rig.summaries++
		go rig.tr.abort()
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(5 * time.Second):
			return "## late", nil
		}
	}
	resp := rig.finish(&nodebridge.TurnError{Name: "Error", Message: g281TooLong, StatusCode: 400})
	if rig.summaries != 1 || len(rig.persisted) != 0 {
		t.Fatalf("%d summary calls, persisted %d", rig.summaries, len(rig.persisted))
	}
	if got := rig.th.types(); !strings.HasSuffix(got, "context_compaction_started,context_compacted") {
		t.Fatalf("broadcasts %s", got)
	}
	if rig.tr.localRetry != nil || len(resp.GenerationError) > 0 || resp.EndState != "" {
		t.Fatalf("a stopped turn went on: retry %v, %+v", rig.tr.localRetry, resp)
	}
}

// A summary that cannot be saved still closes the compaction.
func TestTokenLimitCompactionClosesWhenNotSaved(t *testing.T) {
	rig := g281Turn(t, `{"enabled":true,"keepRecentMessages":4}`)
	rig.tr.r.PersistCompaction = func(context.Context, *sql.DB, []byte) ([]string, error) {
		return nil, errors.New("database is locked")
	}
	rig.finish(&nodebridge.TurnError{Name: "Error", Message: g281TooLong, StatusCode: 400})
	if got := rig.th.types(); !strings.Contains(got, "context_compaction_started,context_compacted") {
		t.Fatalf("broadcasts %s", got)
	}
}
