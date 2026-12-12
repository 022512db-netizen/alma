package turns

import (
	"bytes"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

type panicWriter struct{}

func (panicWriter) Write([]byte) (int, error) { panic("nil bufio.Writer") }

// A bash stream's flush that lands after the request ended writes nothing
// and never takes the server down (Discord: SongRenShuo).
func TestSubagentEmitAfterRequestEnded(t *testing.T) {
	var buf bytes.Buffer
	run := &subagentRun{id: "r1", w: &buf}
	run.emit(jsjson.Obj("type", "text", "text", "a"))
	run.finish()
	run.emit(jsjson.Obj("type", "text", "text", "b"))
	run.keepAlive()
	if got := buf.String(); got != "{\"type\":\"text\",\"text\":\"a\"}\n" {
		t.Fatalf("wrote %q", got)
	}
	gone := &subagentRun{id: "r2", w: panicWriter{}}
	gone.emit(jsjson.Obj("type", "text", "text", "c"))
	gone.keepAlive()
	if !gone.done {
		t.Fatal("a failed write left the stream open")
	}
}
