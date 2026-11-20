package weixinbridge

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestParseCommand(t *testing.T) {
	for _, c := range []struct {
		in, cmd, args string
		ok            bool
	}{
		{"/help", "help", "", true},
		{"  /New  Second chat  ", "new", "Second chat", true},
		{"/thread 2", "thread", "2", true},
		{"/MODEL 1", "model", "1", true},
		{"/tmp/x.txt 是什么", "", "", false},
		{"/unknown", "", "", false},
		{"hello", "", "", false},
	} {
		cmd, args, ok := parseCommand(c.in)
		if cmd != c.cmd || args != c.args || ok != c.ok {
			t.Errorf("parseCommand(%q) = %q %q %v, want %q %q %v", c.in, cmd, args, ok, c.cmd, c.args, c.ok)
		}
	}
}

func TestThreadTitle(t *testing.T) {
	long := strings.Repeat("字", 45)
	for _, c := range []struct {
		text  string
		media []string
		want  string
	}{
		{"hello   there\n", nil, "WeChat: hello there"},
		{"[引用:earlier] reply", nil, "WeChat: reply"},
		{long, nil, "WeChat: " + strings.Repeat("字", 40) + "…"},
		{"", []string{"image"}, "WeChat: [图片]"},
		{" ", []string{"audio"}, "WeChat: [语音]"},
		{"", []string{"file"}, "WeChat: [文件]"},
		{"", nil, "WeChat Chat"},
	} {
		if got := threadTitle(c.text, c.media); got != c.want {
			t.Errorf("threadTitle(%q, %v) = %q, want %q", c.text, c.media, got, c.want)
		}
	}
}

func TestStripSentPrefix(t *testing.T) {
	for _, c := range []struct{ text, sent, want string }{
		{"Let me check.\n\nDone: ok", "Let me check.", "Done: ok"},
		{"Let  me\ncheck. Done", "Let me check.", "Done"},
		{"Something else", "Let me check.", "Something else"},
		{"  text  ", "", "text"},
		{"短", "短句子", "短"},
	} {
		if got := stripSentPrefix(c.text, c.sent); got != c.want {
			t.Errorf("stripSentPrefix(%q, %q) = %q, want %q", c.text, c.sent, got, c.want)
		}
	}
}

func TestJSParseInt(t *testing.T) {
	for _, c := range []struct {
		in   string
		n    int64
		okay bool
	}{
		{"2", 2, true}, {" 12abc", 12, true}, {"-3", -3, true}, {"x", 0, false}, {"", 0, false},
	} {
		n, ok := jsParseInt(c.in)
		if n != c.n || ok != c.okay {
			t.Errorf("jsParseInt(%q) = %d %v", c.in, n, ok)
		}
	}
}

func TestBackgroundPost(t *testing.T) {
	for _, c := range []struct {
		row      string
		id       string
		personal bool
		ok       bool
	}{
		// alma thread notify / a routine's result: a finished text message.
		{`{"id":"m1","threadId":"t","message":{"id":"m1","role":"assistant","parts":[{"type":"text","text":"Done."}]}}`, "m1", false, true},
		// The personal agent's side reply.
		{`{"id":"m2","message":{"role":"assistant","parts":[{"type":"text","text":"hi"}]},"metadata":{"personal":{"type":"message"}}}`, "m2", true, true},
		{`{"id":"m3","message":{"role":"assistant","parts":[{"type":"step-start"},{"type":"text","text":"r"}],"metadata":{"personal":{"type":"routine"}}}}`, "m3", true, true},
		// A turn's first row: still streaming, or reasoning / a tool call.
		{`{"id":"m4","message":{"role":"assistant","parts":[{"type":"text","text":"Hal","state":"streaming"}]}}`, "", false, false},
		{`{"id":"m5","message":{"role":"assistant","parts":[{"type":"reasoning","text":"…"},{"type":"text","text":"x"}]}}`, "", false, false},
		{`{"id":"m6","message":{"role":"assistant","parts":[]}}`, "", false, false},
		{`{"id":"m7","message":{"role":"user","parts":[{"type":"text","text":"hi"}]}}`, "", false, false},
		{`{"id":"m8","message":{"role":"assistant","parts":[{"type":"text","text":"  "}]}}`, "", false, false},
	} {
		v, err := jsonx.Parse([]byte(c.row))
		if err != nil {
			t.Fatal(err)
		}
		row, _ := jsonx.AsObject(v)
		id, personal, ok := backgroundPost(row)
		if id != c.id || personal != c.personal || ok != c.ok {
			t.Errorf("backgroundPost(%s) = %q %v %v, want %q %v %v", c.row, id, personal, ok, c.id, c.personal, c.ok)
		}
	}
}

func TestMarkDeliveredOnce(t *testing.T) {
	b := newBot(New(Config{}), "x")
	if !b.markDelivered("t", "a") || b.markDelivered("t", "a") {
		t.Fatal("a message goes out once")
	}
	// The thread's completion and its message_added both name it: one send.
	b.lastDelivered["t2"] = "c"
	if b.markDelivered("t2", "c") {
		t.Fatal("the turn's delivered answer was sent again")
	}
	if !b.markDelivered("t", "b") || b.markDelivered("t", "a") {
		t.Fatal("an earlier message came back")
	}
}

func TestAdoptTakesOverGenerations(t *testing.T) {
	s := New(Config{})
	old := newBot(s, "old")
	old.gens["t"] = &gen{threadID: "t", conversationID: "u", reqID: "r1"}
	old.lastDelivered["t"] = "m"
	b := newBot(s, "new")
	b.adopt(old)
	g := b.gens["t"]
	if g == nil || !g.detached || g.reqID != "" || g.conversationID != "u" {
		t.Fatalf("adopted %+v", g)
	}
	if len(old.gens) != 0 || b.lastDelivered["t"] != "m" {
		t.Fatal("state not moved")
	}
	g.stopTimers()
	if g.stopWatchdog != nil {
		g.stopWatchdog()
	}
}
