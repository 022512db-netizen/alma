package herdrtranscript

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const agyLogText = "I1224 10:00:00.000000  %d server.go:1] Starting language server process with pid %d\n" +
	"I1224 10:00:01.000000  %d x.go:1] Streaming conversation %s\n"

// A chat asks for its agy's settings every two seconds. The logs of agys
// long gone are read once, however many there are (over 2,000 they were all
// forgotten and read from the start at every look; Discord: zkydoit), one
// that grows is read on, and one deleted is forgotten.
func TestAgyLogsAreReadOnce(t *testing.T) {
	app := t.TempDir()
	logs := filepath.Join(app, "log")
	if err := os.MkdirAll(logs, 0o755); err != nil {
		t.Fatal(err)
	}
	const n = 2300
	name := func(i int) string { return filepath.Join(logs, fmt.Sprintf("cli-20261224_%06d.log", i)) }
	conv := func(i int) string { return fmt.Sprintf("%08d-1111-4111-8111-111111111111", i) }
	for i := range n {
		if err := os.WriteFile(name(i), fmt.Appendf(nil, agyLogText, i+1, i+1, i+1, conv(i)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	db := func(i int) string {
		return filepath.Join(app, "brain", conv(i), ".system_generated", "logs", "transcript.jsonl")
	}
	if got := AgyLiveSettings(db(n)); got != nil {
		t.Fatalf("no log is of that conversation: %+v", got)
	}
	agyLogs.mu.Lock()
	kept := map[string]*agyLogState{}
	for f, lg := range agyLogs.m {
		if filepath.Dir(f) == logs {
			kept[f] = lg
		}
	}
	agyLogs.mu.Unlock()
	if len(kept) != n {
		t.Fatalf("%d of %d logs are remembered", len(kept), n)
	}
	// Rewritten in place at the same length: a log read again would say so.
	for i := range n {
		if err := os.WriteFile(name(i), fmt.Appendf(nil, agyLogText, i+1, i+1, i+1, conv(n)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Now()
	for range 5 {
		if got := AgyLiveSettings(db(n)); got != nil {
			t.Fatal("a log that had not grown was read again")
		}
	}
	t.Logf("a look at %d logs: %v", n, time.Since(at)/5)

	f, err := os.OpenFile(name(7), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(f, "I1224 10:00:02.000000  8 x.go:1] Streaming conversation %s\n"+
		"I1224 10:00:03.000000  8 x.go:1] Propagating selected model override to backend: label=\"Gemini 3 Pro\"\n", conv(n))
	f.Close()
	if got := AgyLiveSettings(db(n)); got == nil || got.Label == nil || *got.Label != "Gemini 3 Pro" {
		t.Fatalf("the log that grew was not read on: %+v", got)
	}

	if err := os.Remove(name(3)); err != nil {
		t.Fatal(err)
	}
	AgyLiveSettings(db(n + 1))
	agyLogs.mu.Lock()
	_, had := agyLogs.m[name(3)]
	agyLogs.mu.Unlock()
	if had {
		t.Fatal("a deleted log is still remembered")
	}
}
