package weixinbridge

import (
	"strings"
	"testing"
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
