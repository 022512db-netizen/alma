package app

import (
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestA1MessageURI(t *testing.T) {
	if got := a1EncodeSegment("a b(c)!'*~"); got != "a%20b%28c%29%21%27%2A~" {
		t.Fatalf("encode = %q", got)
	}
	slot := "s/1"
	m := &api.Message{ID: "m1", ThreadID: "t 1"}
	if got := a1MessageURI(m); got != "alma://thread/t%201/message/m1" {
		t.Fatalf("id uri = %q", got)
	}
	m.Metadata.SlotID = "meta"
	if got := a1MessageURI(m); got != "alma://thread/t%201/message/meta" {
		t.Fatalf("meta slot uri = %q", got)
	}
	m.SlotID = &slot
	if got := a1MessageURI(m); got != "alma://thread/t%201/message/s%2F1" {
		t.Fatalf("slot uri = %q", got)
	}
}

func TestA1GenErrorText(t *testing.T) {
	data := []byte(`{"error":"boom","model":"openai:gpt-5","providerId":"openai","details":{"message":"Rate limited","statusCode":429,"type":"rate_limit","code":"too_many","responseBody":"{\"error\":{\"message\":\"slow down\"}}"}}`)
	got := a1GenErrorText(data, "x")
	for _, want := range []string{"Rate limited", "Provider openai · Model gpt-5 · HTTP 429 · rate_limit · too_many", "slow down"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %q", want, got)
		}
	}
	// The provider's error object as the message (Discord: Zikki): its
	// words, then its type and code on the meta line, and no claim that
	// the stream gave none.
	zk := []byte(`{"model":"magpie:gpt-6.1-terra","providerId":"magpie","details":{"message":"{\"message\":\"This request was flagged.\",\"type\":\"invalid_request_error\",\"code\":\"misalignment_policy_violation\"}"}}`)
	got = a1GenErrorText(zk, "x")
	if !strings.HasPrefix(got, "This request was flagged.") || !strings.Contains(got, "invalid_request_error · misalignment_policy_violation") ||
		strings.Contains(got, "did not provide") || strings.Contains(got, `{"message"`) {
		t.Fatalf("json message = %q", got)
	}
	if got := a1GenErrorText([]byte(`{}`), "Generation failed"); got != "Generation error" {
		t.Fatalf("fallback = %q", got)
	}
	if got := a1GenErrorText([]byte(`not json`), "Bad thing\n  at foo (x.js:1)\nmore"); got != "Bad thing" {
		t.Fatalf("legacy = %q", got)
	}
	raw := `Error: x responseBody: '{"error":{"message":"quota exceeded"}}'`
	if got := a1SanitizeLegacyError(raw, "fb"); got != "quota exceeded" {
		t.Fatalf("responseBody = %q", got)
	}
	if got := a1SanitizeLegacyError("", "fb"); got != "fb" {
		t.Fatalf("empty = %q", got)
	}
}

func TestA1HeroPopEndpoints(t *testing.T) {
	if op, y, sc := a1HeroPop(0); op != 0 || y != 6 || sc != .85 {
		t.Fatalf("start = %v %v %v", op, y, sc)
	}
	if op, y, sc := a1HeroPop(1); op != 1 || y != 0 || sc != 1 {
		t.Fatalf("end = %v %v %v", op, y, sc)
	}
	if _, y, sc := a1HeroPop(.6); y > .01 || sc < 1.03 {
		t.Fatalf("overshoot = %v %v", y, sc)
	}
}

func TestA1Labels(t *testing.T) {
	if got := a1CountLabels(0, 0, 0); len(got) != 0 {
		t.Fatalf("empty = %v", got)
	}
	if got := a1CountLabels(2, 3, 1); len(got) != 3 || !strings.Contains(got[0], "2") || !strings.Contains(got[1], "3") || !strings.Contains(got[2], "1") {
		t.Fatalf("counts = %v", got)
	}
	if a1RegenLabel(true) == a1RegenLabel(false) {
		t.Fatal("regenerate-disabled label equals regenerate")
	}
	if a1BatchDeleteTitle(true) == "" || a1BatchDeleteTitle(false) == "" {
		t.Fatal("empty batch-delete title")
	}
	if !strings.Contains(a1BatchDeleteDesc(false, 4), "4") {
		t.Fatalf("desc = %q", a1BatchDeleteDesc(false, 4))
	}
	a := &App{sidebarShown: true}
	collapse, _ := a.a1SbTip("Toggle sidebar")
	a.sidebarShown = false
	expand, _ := a.a1SbTip("Toggle sidebar")
	if collapse == expand {
		t.Fatalf("toggle tip did not follow sidebar state: %q", collapse)
	}
	if aria, tip := a.a1SbTip("Search"); aria == tip {
		t.Fatalf("search aria/tooltip = %q", aria)
	}
	if palOpenBeside == nil || palOpenProjectFile == nil {
		t.Fatal("palette hooks unassigned")
	}
}

func TestA1MenuClampX(t *testing.T) {
	a := &App{}
	if got := a.a1MenuClampX(1200, 1280); got != 1280-msgMenuMinW-msgMenuGap {
		t.Fatalf("unmeasured clamp = %v", got)
	}
	a.a1().menuW = 240
	if got := a.a1MenuClampX(1200, 1280); got != 1280-240-msgMenuGap {
		t.Fatalf("measured clamp = %v", got)
	}
	if got := a.a1MenuClampX(300, 1280); got != 300 {
		t.Fatalf("in-bounds moved: %v", got)
	}
	delete(a1States, a)
}

// A UI language change refetches the hero's suggestions at once, in the new
// language, instead of keeping the old language's pills for five minutes.
func TestA1SuggDueLanguage(t *testing.T) {
	s := &a1State{}
	t0 := time.Now()
	if !s.a1SuggDue("zh", t0) {
		t.Fatal("first fetch")
	}
	s.suggLoading, s.suggAt, s.suggLang, s.suggSeq = true, t0, "zh", 1
	if s.a1SuggDue("zh", t0) {
		t.Fatal("in flight")
	}
	s.suggLoading, s.sugg = false, []string{"继续"}
	if s.a1SuggDue("zh", t0.Add(time.Minute)) {
		t.Fatal("deduped within five minutes")
	}
	if !s.a1SuggDue("zh", t0.Add(a1SuggDedupe)) {
		t.Fatal("due after five minutes")
	}
	if !s.a1SuggDue("en", t0.Add(time.Minute)) || s.sugg != nil || s.suggSeq != 2 {
		t.Fatalf("language change: %+v", s)
	}
	// A request still out in the old language is dropped too.
	s.suggLoading, s.suggAt, s.suggLang = true, t0, "en"
	if !s.a1SuggDue("ja", t0) || s.suggLoading || s.suggSeq != 3 {
		t.Fatalf("in flight, language change: %+v", s)
	}
}
