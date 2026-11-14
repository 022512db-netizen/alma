package plan

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func mustParse(t *testing.T, s string) any {
	t.Helper()
	v, err := jsonx.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestValidateManifestErrors(t *testing.T) {
	_, err := validateManifest(mustParse(t, `{"tasks":[]}`), "x")
	var we *weaveError
	if !errors.As(err, &we) {
		t.Fatalf("err = %v", err)
	}
	for _, want := range []string{
		"plan.title is required (short name for the plan)",
		`plan.goal is required (what "done" means overall)`,
		"plan.tasks must be a non-empty array",
	} {
		if !strings.Contains(we.msg, want) {
			t.Errorf("missing %q in %q", want, we.msg)
		}
	}
	if _, err := validateManifest(mustParse(t, `{"title":"a","goal":"b","tasks":[null]}`), "x"); err != errDefer {
		t.Fatalf("null task: %v", err)
	}
}

func TestIndent2(t *testing.T) {
	got := string(indent2(mustParse(t, `{"a":[1,{"b":"c"}],"d":{},"e":[]}`)))
	want := "{\n  \"a\": [\n    1,\n    {\n      \"b\": \"c\"\n    }\n  ],\n  \"d\": {},\n  \"e\": []\n}"
	if got != want {
		t.Fatalf("got %q", got)
	}
}

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{
		"Hello, World!": "hello-world",
		"  ":            "plan",
		"日本語 Plan 2":    "plan-2",
	} {
		if got, ok := slug(in); !ok || got != want {
			t.Errorf("slug(%q) = %q %v", in, got, ok)
		}
	}
	if _, ok := slug("K"); ok {
		t.Error("Kelvin sign should defer")
	}
}

func TestDecodeUTF8AndJSLen(t *testing.T) {
	if got := decodeUTF8([]byte{'a', 0xe2, 0x82, 'b'}); got != "a�b" {
		t.Fatalf("decodeUTF8 = %q", got)
	}
	if n := jsLen("a😀"); n != 3 {
		t.Fatalf("jsLen = %d", n)
	}
}

func TestLifecycle(t *testing.T) {
	e := &engine{root: t.TempDir(), now: func() time.Time { return time.Unix(0, 0) }}
	m, err := validateManifest(mustParse(t, `{"title":"P","goal":"G","tasks":[
		{"id":"T1","title":"one","blocks":[{"id":"impl","title":"Impl","type":"implementation","instructions":"do"}]}]}`), e.iso())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.setPlan(m, false, " th1 "); err != nil {
		t.Fatal(err)
	}
	if err := e.claimOwnership("other"); err == nil {
		t.Fatal("foreign thread claimed the plan")
	}
	claim, err := e.claimNext()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(jsonx.Marshal(claim)), "T1:impl") {
		t.Fatalf("claim = %s", jsonx.Marshal(claim))
	}
	if _, err := e.submitResult("T1:impl", "done it"); err != nil {
		t.Fatal(err)
	}
	snap, err := e.snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if d, tot := snapProgress(snap); d != 1 || tot != 1 {
		t.Fatalf("progress = %d/%d (%s)", d, tot, jsonx.Marshal(snap))
	}
	if _, err := e.setPlan(m, false, ""); err != nil {
		t.Fatalf("replacing a finished plan: %v", err)
	}
}
