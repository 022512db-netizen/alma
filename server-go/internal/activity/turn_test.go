package activity

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCutSystemSuffix(t *testing.T) {
	for in, want := range map[string]string{
		"hi":                       "hi",
		"hi\n\n## Guidelines\nx":   "hi",
		"hi\n\n##x":                "hi\n\n##x",
		"hi\n\n---":                "hi",
		"hi\n\n---  \nmore":        "hi",
		"hi\n\n--- x":              "hi\n\n--- x",
		"hi\n\n---　 ":              "hi",
		"a\n\n--- x\n\n## y":       "a\n\n--- x",
		"a\n\n## b":                "a",
		"no separator\n## heading": "no separator\n## heading",
		"a\n\n---\r\nb":            "a",
	} {
		if got := cutSystemSuffix(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestLooksLikeGreeting(t *testing.T) {
	for in, want := range map[string]bool{
		"hi": true, "Hiii!!": true, "HELLO~": true, "good  morning.": true, "Good　Night": true,
		"你好": true, "早上好！": false, "早上好!": true, "在吗？": false, "在吗?": true, "HI呀": true, "こんにちは。": true,
		"안녕하세요!": true, "hi there": false, "": false, "hey" + strings.Repeat("!", 28): false,
		"hey" + strings.Repeat("!", 27): true, "supper": false,
	} {
		got, ok := looksLikeGreeting(in)
		if !ok || got != want {
			t.Errorf("%q: got %v ok=%v, want %v", in, got, ok, want)
		}
	}
	if _, ok := looksLikeGreeting("ſup"); ok {
		t.Error("long s must stay in Node")
	}
}

func TestExtractUserInput(t *testing.T) {
	for in, want := range map[string]string{
		`null`:                 "",
		`"  hey \n\n## Rules"`: "hey",
		`[{"type":"text","text":"memories"},{"type":"image","text":null},{"type":"text","text":" hi "}]`: "hi",
		`[{"type":"image","text":"x"}]`: "",
		`[]`:                            "",
	} {
		got, err := extractUserInput(json.RawMessage(in))
		if err != nil || got != want {
			t.Errorf("%s: got %q err %v, want %q", in, got, err, want)
		}
	}
}

func TestTurnContextDigest(t *testing.T) {
	f := setup(t)
	now := float64(f.now.UnixMilli())
	f.exec(t, `INSERT INTO activity_sessions (id, started_at, ended_at, duration_ms, app_names, event_count, snapshot_count, analysis_status, analysis_title, analysis_description, created_at, updated_at) VALUES
		('open', ?, NULL, NULL, '["Xcode","Safari","Mail","Notes"]', 7, 3, 'pending', NULL, NULL, 0, 0),
		('a1', ?, ?, 1800000, '["Code"]', 1, 1, 'analyzed', 'Fixed the parser', 'Long  description
		with   spaces', 0, 0),
		('a2', ?, ?, 600000, '["Code"]', 1, 1, 'not_worth', 'x', NULL, 0, 0)`,
		now-5*60000, now-3*3600000, now-3*3600000+1800000, now-90*60000, now-80*60000)
	tc, err := ComputeTurnContext(f.db, f.now, &TurnContextRequest{LastUser: json.RawMessage(`"hi!"`)})
	if err != nil || !tc.Greeting || tc.Digest == nil {
		t.Fatalf("tc %+v err %v", tc, err)
	}
	want := "## Recent activity context\n" +
		"- Currently active: Xcode, Safari, Mail (5 min, 7 events, 3 snapshots)\n" +
		"- Today so far: 40 min across 3 sessions — top: Code (40m), Xcode (1m), Safari (1m)\n" +
		"- Recent sessions (last 2880 min):\n" +
		"  - 3h ago, ~30m: **Fixed the parser** — Long description with spaces"
	if *tc.Digest != want {
		t.Errorf("digest:\n%s\nwant:\n%s", *tc.Digest, want)
	}
	if !strings.Contains(*tc.Hint, `The user just said "hi!" — a bare greeting`) {
		t.Errorf("hint %s", *tc.Hint)
	}
	tc, err = ComputeTurnContext(f.db, f.now, &TurnContextRequest{LastUser: json.RawMessage(`"fix the build"`)})
	if err != nil || tc.Greeting || tc.Digest != nil || tc.UserInput != "fix the build" || !strings.HasPrefix(tc.CapabilityHint, "## Activity Recorder (enabled)") {
		t.Fatalf("non-greeting %+v err %v", tc, err)
	}
}

func TestServeTurnContextEmpty(t *testing.T) {
	f := setup(t)
	rec := httptest.NewRecorder()
	ServeTurnContext(rec, httptest.NewRequest("POST", TurnContextPath, strings.NewReader(`{"lastUser":"hello"}`)), f.db, f.now)
	if got := rec.Body.String(); !strings.HasPrefix(got, `{"result":{"userInput":"hello","greeting":true,"digest":null,"hint":null,"capabilityHint":"## Activity Recorder`) {
		t.Errorf("got %s", got)
	}
	rec = httptest.NewRecorder()
	ServeTurnContext(rec, httptest.NewRequest("POST", TurnContextPath, strings.NewReader(`{"lastUser":"ſup"}`)), f.db, f.now)
	if got := rec.Body.String(); !strings.HasPrefix(got, `{"fallback":`) {
		t.Errorf("got %s", got)
	}
}
