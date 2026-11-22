package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The bench hooks let cmd/framebench drive a real window with the same
// state the Electron app sees on a long chat, without a backend.

// BenchReply is a reply in the shape real ones take: prose, a list, a
// table and code.
const BenchReply = "Here is **a detailed answer** with `inline code`, a [link](https://alma.now) and more prose so the paragraph wraps across several lines in the chat column.\n\n" +
	"1. First item with some words\n2. Second item\n3. Third item\n\n" +
	"| Name | Value |\n|---|---|\n| alpha | 1 |\n| beta | 2 |\n\n" +
	"```go\nfunc main() {\n\tfor i := 0; i < 10; i++ {\n\t\tfmt.Println(i)\n\t}\n}\n```\n\nAnd a closing paragraph."

func benchEvent(a *App, typ string, data any) {
	b, _ := json.Marshal(data)
	a.handleEvent(api.Event{Type: typ, Data: b})
}

func benchMsg(id, role, text string, depth int) api.Message {
	return api.Message{
		ID: id, ThreadID: "bench",
		Message:  api.UIMessage{ID: id, Role: role, Parts: []api.Part{{Type: "text", Text: text}}},
		Metadata: api.Meta{Depth: &depth},
	}
}

// BenchLoad opens a thread of turns question/answer pairs and starts an
// empty reply streaming at its end. Call on the UI thread.
func (a *App) BenchLoad(turns int) {
	a.threadsReady = true
	a.connected = true
	a.threads = []api.Thread{{ID: "bench", Title: "Frame bench", UpdatedAt: time.Now().UTC().Format(time.RFC3339)}}
	a.current = "bench"
	ts := a.state("bench")
	ts.data = &api.ThreadWithMessages{Thread: a.threads[0]}
	for i := 0; i < turns; i++ {
		benchEvent(a, "message_added", benchMsg(fmt.Sprintf("u%d", i), "user", fmt.Sprintf("Question number %d about something?", i), 2*i))
		benchEvent(a, "message_added", benchMsg(fmt.Sprintf("a%d", i), "assistant", BenchReply, 2*i+1))
	}
	benchEvent(a, "thread_generating", map[string]any{"id": "bench", "isGenerating": true})
	benchEvent(a, "message_added", benchMsg("u-new", "user", "Stream please", 2*turns))
	benchEvent(a, "message_added", benchMsg("a-new", "assistant", "", 2*turns+1))
}

// BenchWords is what BenchStream appends, word by word.
func BenchWords() []string { return strings.SplitAfter(strings.Repeat(BenchReply+"\n\n", 4), " ") }

// BenchStream appends one streamed word (seq counts from 1).
func (a *App) BenchStream(seq int, word string) {
	benchEvent(a, "message_delta", map[string]any{"messageId": "a-new", "threadId": "bench", "deltas": []map[string]any{
		{"type": "text_append", "seq": seq, "partIndex": 0, "text": word},
	}})
}

// BenchEndStream finishes the streamed reply.
func (a *App) BenchEndStream() {
	benchEvent(a, "generation_completed", map[string]any{"threadId": "bench"})
	benchEvent(a, "thread_generating", map[string]any{"id": "bench", "isGenerating": false})
}

// BenchRows is how many rows the bench thread shows.
func (a *App) BenchRows() int {
	if ts := a.states["bench"]; ts != nil && ts.data != nil {
		return len(ts.data.Messages)
	}
	return 0
}

// BenchScrollTo puts row at the top of the chat.
func (a *App) BenchScrollTo(row int) {
	if ts := a.states["bench"]; ts != nil {
		ts.list.ScrollTo(row, ui.Start)
	}
}

// BenchOpen opens snap as the current chat, as a fetch brings it. Call on
// the UI thread.
func (a *App) BenchOpen(snap *api.ThreadWithMessages) {
	a.threadsReady = true
	a.connected = true
	a.sb.wsAsked = true
	a.threads = []api.Thread{snap.Thread}
	a.openThread(snap.Thread.ID)
	ts := a.state(snap.Thread.ID)
	a.setMessages(ts, snap, "fetch")
}

// BenchRails opens every activity rail as the timeline, as BenchScrollBy
// meets them.
var BenchRails bool

// BenchScrollBy scrolls the current chat by dy points and returns its
// offset, content height and viewport height.
func (a *App) BenchScrollBy(dy float64) (offset, content, viewport float64) {
	if BenchRails {
		for _, st := range a.msgState().segs {
			st.timeline = true
		}
	}
	if ts := a.states[a.current]; ts != nil {
		ts.list.ScrollBy(dy)
		return ts.list.Metrics()
	}
	return 0, 0, 0
}
