package speechtext

import (
	"errors"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestB56Split(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"", ""},
		{"```go\nx\n```", ""},
		{"# Hello **world**. Visit https://x.y/z now!", "Hello world.|Visit now!"},
		{"今天 天气 很好。我们去公园（😀）吧！", "今天天气很好。|我们去公园吧！"},
		{"Use the API and CLI tools.", "Use the a p i and c l i tools."},
		{"版本 3.5 发布，范围 1—3。", "版本 3.5 发布，范围 1到3。"},
		{"a # not heading? x", "a not heading?|x"},
		{"line one\r- item", "line one\ritem"},
		{"https://a.b/c rest", "rest"},
		{strings.Repeat("中", 70), strings.Repeat("中", 30) + "|" + strings.Repeat("中", 30) + "|" + strings.Repeat("中", 10)},
		{"——", "，"},
		{"Hi. ...", "Hi. ..."},
	} {
		if got := strings.Join(Split(c.in), "|"); got != c.want {
			t.Errorf("Split(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	if DominantLang("abc") != "en" || DominantLang("abc中") != "zh" || DominantLang("123") != "zh" {
		t.Fatal("lang")
	}
}

func TestB56Route(t *testing.T) {
	reg := router.New("")
	Register(reg)
	rec, err := routetest.Do(t, reg, "POST", "/api/tts/speech/split", `{"text":"One. Two!"}`)
	if err != nil || rec.Code != 200 || rec.Body.String() != `{"sentences":["One.","Two!"]}` {
		t.Fatalf("split: %v %d %s", err, rec.Code, rec.Body)
	}
	for _, b := range []string{`{"text":1}`, `{}`} {
		rec, err = routetest.Do(t, reg, "POST", "/api/tts/speech/split", b)
		if err != nil || rec.Code != 400 || rec.Body.String() != `{"error":"text is required"}` {
			t.Fatalf("%s: %v %d %s", b, err, rec.Code, rec.Body)
		}
	}
	for _, b := range []string{`[1]`, `{`, `{"text":"\ud800"}`} {
		if _, err := routetest.Do(t, reg, "POST", "/api/tts/speech/split", b); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%s: %v", b, err)
		}
	}
}
