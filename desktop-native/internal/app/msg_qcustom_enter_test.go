package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// Enter in a question's own-answer field goes on to the next question, and
// answers on the last; Shift+Enter breaks the line (Discord: chasezhang.).
func TestQuestionCustomAnswerEnter(t *testing.T) {
	var mu sync.Mutex
	var got []api.QuestionResponse
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/handoff/user-questions" && r.Method == "POST" {
			var body struct {
				Response api.QuestionResponse `json:"response"`
			}
			json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			got = append(got, body.Response)
			mu.Unlock()
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	a, ts := liveApp()
	s := a.msgPending()
	s.client = api.NewClient(srv.URL)
	s.questions = []api.QuestionRequest{{RequestID: "R", ThreadID: ts.id, Questions: []api.Question{
		{Question: "Which colour?", Options: []api.QuestionOption{{Label: "Red"}, {Label: "Blue"}}},
		{Question: "Anything else?"},
	}}}
	view := func(c *ui.Context) {
		pl := a.palette(c)
		ui.Column(c).Fill().Background(pl.Background).Padding(40).Children(func() {
			a.msgQuestionCards(c, pl, ts)
		})
	}
	tt := ui.NewTester(view, 900, 600)
	frames := func(n int) {
		for i := 0; i < n; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	frames(2)
	if !tt.HasText("Which colour?") {
		t.Fatalf("no card; texts: %s", strings.Join(tt.Texts(), " | "))
	}
	ph := "Other… tell Alma what to do"
	if err := tt.Click(ph); err != nil {
		t.Fatalf("own-answer field: %v; texts: %s", err, strings.Join(tt.Texts(), " | "))
	}
	frames(2)
	tt.Type("Green")
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type("or teal")
	frames(2)
	d := s.drafts["R"]
	if d == nil || d.custom[0] != "Green\nor teal" || d.idx != 0 {
		t.Fatalf("Shift+Enter: draft %+v, want two lines on question 1", d)
	}

	tt.Key(0, ui.KeyEnter)
	frames(3)
	if d.idx != 1 || d.custom[0] != "Green\nor teal" || !tt.HasText("Anything else?") {
		t.Fatalf("Enter did not go on to question 2: idx %d, answer %q", d.idx, d.custom[0])
	}
	// The next question's field has the keys. Enter while an input method
	// composes commits the word and stays on the question.
	tt.Compose("bu", 2)
	frames(1)
	tt.Key(0, ui.KeyEnter)
	frames(2)
	if d.idx != 1 {
		t.Fatalf("Enter in a composition left question 2 (idx %d)", d.idx)
	}
	tt.Compose("", 0)
	tt.Type("No")
	frames(2)
	if d.custom[1] != "buNo" {
		t.Fatalf("typing after Enter went elsewhere: question 2's answer %q", d.custom[1])
	}

	tt.Key(0, ui.KeyEnter)
	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		n := len(got)
		mu.Unlock()
		if n > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("Enter on the last question sent no answer")
		}
		frames(1)
		time.Sleep(5 * time.Millisecond)
	}
	mu.Lock()
	r := got[0]
	mu.Unlock()
	if r.Action != "accept" || len(r.Answers) != 2 || r.Answers[0].Custom != "Green\nor teal" || r.Answers[1].Custom != "buNo" {
		t.Fatalf("sent %+v", r)
	}
}

// An empty own-answer field takes Enter without a blank line or an answer.
func TestQuestionCustomAnswerEnterEmpty(t *testing.T) {
	a, ts := liveApp()
	s := a.msgPending()
	s.questions = []api.QuestionRequest{{RequestID: "R", ThreadID: ts.id, Questions: []api.Question{{Question: "Why?"}}}}
	s.drafts["R"] = &msgQDraft{sel: make([][]string, 1), custom: make([]string, 1)}
	if !a.msgQCustomEnter("R", 0, "") || s.drafts["R"].custom[0] != "" || s.responding["R"] {
		t.Fatal("an empty answer went, or Enter fell through to a new line")
	}
	if a.msgQCustomEnter("R", 1, "x") || a.msgQCustomEnter("other", 0, "x") {
		t.Fatal("Enter answered a question that isn't shown")
	}
}
