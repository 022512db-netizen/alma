package app

import "testing"

func TestMsgParseQuote(t *testing.T) {
	q, rest := msgParseQuote("<quote><file_path>a/b.go</file_path><start_line>3</start_line><end_line>5</end_line><content>x\ny</content></quote>  hi ")
	if q == nil || q.filePath != "a/b.go" || q.start != 3 || q.end != 5 || q.content != "x\ny" || rest != "hi" {
		t.Fatalf("got %+v %q", q, rest)
	}
	q, rest = msgParseQuote("<quote><file_path>f</file_path><content>c</content></quote>ok")
	if q == nil || q.start != 1 || q.end != 1 || rest != "ok" {
		t.Fatalf("legacy: %+v %q", q, rest)
	}
	if q, rest = msgParseQuote("hello <quote>"); q != nil || rest != "hello <quote>" {
		t.Fatalf("plain: %+v %q", q, rest)
	}
	if s := msgStripHidden("a <appshot x=1>zz</appshot> b"); s != "a  b" {
		t.Fatalf("strip: %q", s)
	}
}
