package herdr

import (
	"context"
	"encoding/json"
	"errors"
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

// agy in a folder new to it asks whether to trust it before its input box
// shows. The first message waits for the answer, unsent, instead of going
// at the end of the wait into herdr-core's "t30 is blocked (permission)"
// (Discord: HuanCheng Bai).
func TestAgyFirstPromptHeldByTrustQuestion(t *testing.T) {
	trust := agyScreen(t, "trust-folder.txt")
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
			res = map[string]any{"read": map[string]any{"text": trust}}
		case "agent.prompt":
			prompted = true
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"result": res})
	}))
	defer srv.Close()
	oldPoll := inputBoxPoll
	inputBoxPoll = time.Millisecond
	defer func() { inputBoxPoll = oldPoll }()

	s := NewStore(BackendFor(LocalHostID, srv.URL, ""))
	start := time.Now()
	id, err := s.StartPromptSteps(context.Background(), "p1", "agy", "hello", nil)
	if !errors.Is(err, ErrAgentAsks) || id != "p1" {
		t.Fatalf("StartPromptSteps = %q, %v; want p1, ErrAgentAsks", id, err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("took %v: it waited out the input box", d)
	}
	mu.Lock()
	defer mu.Unlock()
	if prompted {
		t.Error("agent.prompt sent into the trust question")
	}
}

func TestAgyTrustQuestionParses(t *testing.T) {
	s := agyScreen(t, "trust-folder.txt")
	if !ScreenDialog(s) || InputBoxShows(s) {
		t.Fatalf("ScreenDialog=%v InputBoxShows=%v", ScreenDialog(s), InputBoxShows(s))
	}
	p := ParsePrompt(PromptStripAnsi(s))
	if p == nil || p.Question == nil {
		t.Fatalf("no prompt: %+v", p)
	}
	if *p.Question != "Do you trust the contents of this project?" {
		t.Errorf("question %q", *p.Question)
	}
	if len(p.Options) != 2 || p.Options[0].Label != "Yes, I trust this folder" || p.Options[1].Label != "No, exit" || !p.Options[0].Selected {
		t.Errorf("options %+v", p.Options)
	}
	if p.Context == nil || p.Context.Title != "Accessing workspace: /Users/me/projects/demo" ||
		len(p.Context.Detail) != 1 || p.Context.Detail[0] != "Antigravity CLI requires permission to read, edit, and execute files here." {
		t.Errorf("context %+v", p.Context)
	}
}
