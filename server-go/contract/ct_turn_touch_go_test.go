//go:build contract

package contract

import (
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(turn-touch): a Go turn's streaming rows no longer ask Node
// (/turn/row touch) before each write; Node pushes turn_aborted and, when
// send-photo splices a picture into the live reply, turn_injected. The
// picture must still reach the streamed row while the reply streams, and
// the row, its gallery rows and the stop must match node mode (the golden
// is recorded there). In go mode the server log proves Go skipped a touch
// ("[turn-touch] turn T: stream row touch answered in Go"); with
// ALMA_NODE_TURN_TOUCH=1 (or ALMA_NODE_TURN_ROW=1) it never does.

func turnTouchInGo() bool {
	return turnRowInGo() && os.Getenv("ALMA_NODE_TURN_TOUCH") != "1"
}

var turnTouchURL = regexp.MustCompile(`"url":"[^"]*"`)

func TestCtTurnTouchGo(t *testing.T) {
	db := ctDB(t)
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	ws := wsDial(t, "/ws/threads")
	r := &b23Rec{t: t, c: c, ws: ws, n: newB22Norm()}
	logFrom := 0
	if b24HasLog(t) {
		logFrom = len(b24Log(t))
	}
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	r.n.add(tid)
	png := t2TempFile(t, "ct-touch-pixel.png", t2PNG)
	stored := func(label, id string) {
		msg, meta := turnRowStored(t, db, id)
		msg = turnTouchURL.ReplaceAllString(msg, `"url":"<url>"`)
		r.line("  " + label + " message " + turnRowNorm(r.n.str(msg)))
		r.line("  " + label + " metadata " + r.n.str(meta))
		r.line("  " + label + " gallery rows " + itoa(turnRowGallery(t, db, id)))
	}

	text := "ct-turntouch " + strings.Repeat("alpha ", 20) + "MID " + strings.Repeat("beta ", 100) + "END"
	llm.On(tfStream("ct-turntouch"), mockllm.Reply{Text: text, Delay: 40 * time.Millisecond, Hold: true})
	mark := generate(t, ws, tid, model, "ct-turntouch")
	id := r.waitAssistant(mark, tid)
	r.rowLabel(id)
	r.waitJSON(mark, tid, "MID ", "streamed MID")
	// route: POST /api/threads/:threadId/send-photo
	v := c.post("/api/threads/"+esc(tid)+"/send-photo", map[string]any{"filePath": png, "caption": "ct touch pixel", "messageId": id}).Want(200).Obj()
	r.line("send-photo injected=" + boolStr(v["injected"] == true) + " same row=" + boolStr(str(v["messageId"]) == id))
	r.waitAppend(mark, tid, "END")
	eventually(t, 20*time.Second, "streamed row holds the picture and END", func() bool {
		msg, _ := turnRowStored(t, db, id)
		return strings.Contains(msg, "END") && strings.Contains(msg, `"type":"file"`) && strings.Contains(msg, "ct touch pixel")
	})
	stored("held", id)

	smark := tfSend(ws, "stop_generation", map[string]any{"threadId": tid})
	r.settleStopped(smark, tid)
	stored("stopped", id)
	r.rows(tid)

	goldenCompare(t, "turn-touch-go.golden.txt", r.lines)

	if !b24HasLog(t) {
		return
	}
	all := b24Log(t)
	skipped := strings.Contains(all[logFrom:], "[turn-touch] turn ")
	if skipped != turnTouchInGo() {
		t.Errorf("Go skipped a touch = %v, want %v (mode %s, ALMA_NODE_TURN_TOUCH=%q, ALMA_NODE_TURN_ROW=%q)",
			skipped, turnTouchInGo(), ctServer(), os.Getenv("ALMA_NODE_TURN_TOUCH"), os.Getenv("ALMA_NODE_TURN_ROW"))
	}
}
