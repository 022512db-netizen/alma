package herdr

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A read that came back with every line asked for has more above it, also
// when the screen's last rows are blank.
func TestReadHistoryCountsBlankRows(t *testing.T) {
	text := strings.Repeat("line\n", 480) + strings.Repeat("\n", 19)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"result": map[string]any{"read": map[string]any{"text": text}}})
	}))
	defer srv.Close()
	b := &Backend{Base: srv.URL, HTTP: srv.Client()}
	got, ok, full := b.ReadHistory(context.Background(), "p", 24, HistoryLines)
	if n := strings.Count(got, "\n") + 1; n != 480 || !ok || !full {
		t.Fatalf("%d lines, ok %v, full %v; want 480, true, true", n, ok, full)
	}
	text = strings.Repeat("line\n", 99) + "line"
	if _, ok, full := b.ReadHistory(context.Background(), "p", 24, HistoryLines); !ok || full {
		t.Fatalf("a short history: ok %v, full %v; want true, false", ok, full)
	}
}

func TestHistoryNextGrowsToMax(t *testing.T) {
	n, steps := HistoryNext(0), 1
	if n != HistoryLines {
		t.Fatalf("first read %d, want %d", n, HistoryLines)
	}
	for {
		next := HistoryNext(n)
		if next == 0 {
			break
		}
		if next <= n {
			t.Fatalf("after %d: %d, want more", n, next)
		}
		n, steps = next, steps+1
	}
	if n != HistoryMax || steps > 6 {
		t.Fatalf("ended at %d after %d reads, want %d", n, steps, HistoryMax)
	}
}
