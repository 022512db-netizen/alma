package app

import (
	"encoding/binary"
	"strings"
	"testing"
)

func TestAsSerialiseAndInject(t *testing.T) {
	long := strings.Repeat("é", 4005)
	ctxs := map[string]*asCtx{
		"/a.jpg": {axText: "Hello", appName: "Safari", bundleID: "com.apple.Safari", windowTitle: "Example"},
		"/b.jpg": {axText: long, appName: "Notes", bundleID: "com.apple.Notes"},
		"/c.jpg": {axText: "  ", appName: "Empty", bundleID: "x"},
	}
	atts := []*cmpAtt{{filePath: "/a.jpg"}, {filePath: ""}, {filePath: "/c.jpg"}, {filePath: "/b.jpg"}, {filePath: "/gone.jpg"}}
	got := asSerialise(ctxs, atts)
	want1 := "<appshot app=\"com.apple.Safari\" name=\"Safari\">\n# Appshot of Safari · Example\n\nHello\n</appshot>"
	want2 := "<appshot app=\"com.apple.Notes\" name=\"Notes\">\n# Appshot of Notes\n\n" + strings.Repeat("é", 4000) + "\n…(truncated)\n</appshot>"
	if got != want1+"\n\n"+want2 {
		t.Fatalf("serialise:\n%q", got[:min(len(got), 300)])
	}

	a := &App{as: &asService{ctxs: ctxs}}
	if out := a.asInject("question", atts[:1]); out != want1+"\n\nquestion" {
		t.Fatalf("inject = %q", out)
	}
	if a.as.ctxs != nil {
		t.Fatal("contexts not cleared after submit")
	}
	if out := a.asInject("plain", atts); out != "plain" {
		t.Fatalf("no contexts: %q", out)
	}
	a.as.ctxs = map[string]*asCtx{"/a.jpg": {axText: "Hi", appName: "S", bundleID: "b"}}
	if out := a.asInject("  ", atts[:1]); !strings.HasSuffix(out, "</appshot>") || strings.Contains(out, "\n\n  ") {
		t.Fatalf("blank text: %q", out)
	}
}

func TestAsContextUpdateAndForget(t *testing.T) {
	a := &App{as: &asService{ctxs: map[string]*asCtx{"/a.jpg": {}, "/b.jpg": {axText: "first"}}}}
	a.asContextUpdate("/a.jpg", "late")
	a.asContextUpdate("/b.jpg", "second")
	a.asContextUpdate("/x.jpg", "nobody")
	if a.as.ctxs["/a.jpg"].axText != "late" || a.as.ctxs["/b.jpg"].axText != "first" || a.as.ctxs["/x.jpg"] != nil {
		t.Fatalf("update: %+v", a.as.ctxs)
	}
	a.asForget(&cmpAtt{filePath: "/a.jpg"})
	if _, ok := a.as.ctxs["/a.jpg"]; ok {
		t.Fatal("forget kept the context")
	}
	a.as.focus = true
	if !a.asTakeFocus() || a.asTakeFocus() {
		t.Fatal("focus is one-shot")
	}
}

func TestAsShutterWAV(t *testing.T) {
	b := asShutterWAV()
	n := int(asSoundRate * asSoundDur)
	if string(b[:4]) != "RIFF" || string(b[8:16]) != "WAVEfmt " || len(b) != 44+2*n {
		t.Fatalf("header/len: %q %d", b[:16], len(b))
	}
	if binary.LittleEndian.Uint32(b[24:]) != asSoundRate || binary.LittleEndian.Uint32(b[40:]) != uint32(2*n) {
		t.Fatal("rate/data size")
	}
	if last := int16(binary.LittleEndian.Uint16(b[len(b)-2:])); last != 0 {
		t.Fatalf("fade-out ends at %d", last)
	}
}
