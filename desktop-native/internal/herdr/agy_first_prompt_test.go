package herdr

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// agy 1.5.30 starting in a shell (captured every 0.5s): the shell's line
// with "agy" typed, then its box and "? for shortcuts" about a second in,
// then the same box redrawn with the plan and model.
func TestAgyStartupInputBox(t *testing.T) {
	if InputBoxShows(agyScreen(t, "startup-shell.txt")) {
		t.Error("the shell agy was typed in read as agy's input box")
	}
	for _, n := range []string{"startup-box.txt", "startup-ready.txt"} {
		if !InputBoxShows(agyScreen(t, n)) {
			t.Errorf("%s: input box not seen", n)
		}
	}
}

// A new agy chat's first message waits for agy's input box: sent while the
// pane still shows the shell, agy dropped it (Discord: Cerk). Other agents
// aren't held back.
func TestAgyFirstPromptWaitsForInputBox(t *testing.T) {
	shell, box := agyScreen(t, "startup-shell.txt"), agyScreen(t, "startup-box.txt")
	for _, tc := range []struct {
		agent AgentKind
		reads int // pane.read answers before the box is there
		want  int // reads before agent.prompt
	}{
		{"agy", 3, 4},
		{"claude", 3, 0},
	} {
		t.Run(string(tc.agent), func(t *testing.T) {
			var mu sync.Mutex
			reads, readsAtPrompt := 0, -1
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Method string `json:"method"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				mu.Lock()
				defer mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				res := map[string]any{}
				switch body.Method {
				case "pane.read":
					text := shell
					if reads >= tc.reads {
						text = box
					}
					reads++
					res = map[string]any{"read": map[string]any{"text": text}}
				case "agent.prompt":
					readsAtPrompt = reads
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"result": res})
			}))
			defer srv.Close()
			oldPoll := inputBoxPoll
			inputBoxPoll = time.Millisecond
			defer func() { inputBoxPoll = oldPoll }()

			s := NewStore(BackendFor(LocalHostID, srv.URL, ""))
			if _, err := s.StartPromptSteps(context.Background(), "p1", tc.agent, "hello", nil); err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			defer mu.Unlock()
			if readsAtPrompt != tc.want {
				t.Errorf("agent.prompt after %d reads, want %d", readsAtPrompt, tc.want)
			}
		})
	}
}

// An agy whose box never shows (a trust question, an older agy) still gets
// its message once the wait is up.
func TestAgyFirstPromptGoesAfterTheWait(t *testing.T) {
	shell := agyScreen(t, "startup-shell.txt")
	var mu sync.Mutex
	prompted := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Method string `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		res := map[string]any{}
		switch body.Method {
		case "pane.read":
			res = map[string]any{"read": map[string]any{"text": shell}}
		case "agent.prompt":
			prompted = true
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"result": res})
	}))
	defer srv.Close()
	oldWait, oldPoll := inputBoxWait, inputBoxPoll
	inputBoxWait, inputBoxPoll = 50*time.Millisecond, time.Millisecond
	defer func() { inputBoxWait, inputBoxPoll = oldWait, oldPoll }()

	s := NewStore(BackendFor(LocalHostID, srv.URL, ""))
	if _, err := s.StartPromptSteps(context.Background(), "p1", "agy", "hello", nil); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !prompted {
		t.Error("the message was never sent")
	}
}
