package herdr

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// An omp chat in goal mode is between two rounds when idle, but not when it
// sleeps: no omp runs in its pane then, and its transcript isn't looked at.
func TestPiGoalGoesOnNotWhileAsleep(t *testing.T) {
	home := t.TempDir()
	file := filepath.Join(home, ".omp", "agent", "sessions", "w", "s.jsonl")
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	if err := os.WriteFile(file, []byte(`{"type":"session","version":3,"id":"s1","timestamp":"`+at+`","cwd":"/w"}
{"type":"mode_change","id":"m1","timestamp":"`+at+`","mode":"goal","data":{"goal":{"id":"g1","objective":"fix the tests","status":"active","createdAt":`+jsonx.FormatNumber(float64(time.Now().UnixMilli()))+`}}}
`), 0o600); err != nil {
		t.Fatal(err)
	}
	r := &PaneReaders{Home: home, After: func(float64, func()) {}}
	pane := func(sleeping bool) *jsonx.Object {
		s := jsonx.NewObject()
		s.Set("kind", "path")
		s.Set("value", file)
		p := jsonx.NewObject()
		p.Set("agent", "omp")
		p.Set("agent_status", "idle")
		p.Set("agent_session", s)
		if sleeping {
			p.Set("sleeping", true)
		}
		return p
	}
	if !r.PiGoalGoesOn("p1", pane(false)) {
		t.Fatal("an idle omp in goal mode, just written: not between rounds")
	}
	if r.PiGoalGoesOn("p1", pane(true)) {
		t.Error("a sleeping omp goes on")
	}
	if r.piGoals["p1"] != nil {
		t.Error("a sleeping omp's transcript is still followed")
	}
	if !r.PiGoalGoesOn("p1", pane(false)) {
		t.Error("woken: not between rounds")
	}
}
