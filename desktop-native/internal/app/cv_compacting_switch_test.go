package app

import (
	"encoding/json"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// Leaving a thread while it compacts and coming back found it idle, while
// the server was still compacting it; the sidebar showed nothing either
// (Discord: me9rez).
func TestCVCompactingSurvivesThreadSwitch(t *testing.T) {
	a := New()
	a.current = "t1"
	send := func(typ, data string) { a.handleEvent(api.Event{Type: typ, Data: json.RawMessage(data)}) }

	send("context_compaction_started", `{"threadId":"t1","messageCount":40}`)
	if !a.cv.compacting || !a.sbBusy("t1") {
		t.Fatal("compaction start not shown on the open thread")
	}
	a.current = "t2"
	a.cvGaugeSync()
	if a.cv.compacting {
		t.Fatal("t2 shows t1's compaction")
	}
	if !a.sbBusy("t1") {
		t.Fatal("no sidebar spinner on t1 while it compacts in the background")
	}
	a.current = "t1"
	a.cvGaugeSync()
	if !a.cv.compacting {
		t.Fatal("back on t1 mid-compaction, but it shows idle")
	}

	// It finishes while another thread is open.
	a.current = "t2"
	a.cvGaugeSync()
	send("context_compacted", `{"threadId":"t1","success":true,"compactedMessageCount":30}`)
	a.current = "t1"
	a.cvGaugeSync()
	if a.cv.compacting || a.sbBusy("t1") {
		t.Fatal("finished compaction still shown")
	}

	// A reconnect's snapshot names a thread that is not open.
	a.current = "t2"
	a.cvGaugeSync()
	send("generating_snapshot", `{"threadIds":[],"compacting":["t3"]}`)
	if !a.sbBusy("t3") || a.cv.compacting {
		t.Fatalf("snapshot: t3 busy=%v, open t2 compacting=%v", a.sbBusy("t3"), a.cv.compacting)
	}
}
