package claudesub

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// Reference values from the service's JS xxHash64 and computeFingerprint.
func TestXXHash64(t *testing.T) {
	for _, c := range []struct {
		in         string
		zero, seed uint64
	}{
		{"", 0xef46db3751d8e999, 0x6e798575d82647ed},
		{"abc", 0x44bc2cf5ad770999, 0xceea2ac52c48cf48},
		{"Nobody inspects the spammish repetition", 0xfbcea83c8a378bf1, 0x8fdcb0dde6ee9842},
	} {
		if got := xxHash64([]byte(c.in), 0); got != c.zero {
			t.Errorf("xxh64(%q, 0) = %x, want %x", c.in, got, c.zero)
		}
		if got := xxHash64([]byte(c.in), cchSeed); got != c.seed {
			t.Errorf("xxh64(%q, cch) = %x, want %x", c.in, got, c.seed)
		}
	}
}

func TestSignCCH(t *testing.T) {
	body := `{"system":[{"type":"text","text":"x-anthropic-billing-header: cc_version=2.1.280.abc; cc_entrypoint=cli; cch=00000;"}],"messages":[]}`
	// xxh64(body, CCH_SEED) = 5b3e411f976dfedc → & 0xfffff = dfedc.
	want := strings.Replace(body, "cch=00000;", "cch=dfedc;", 1)
	if got := string(SignCCH([]byte(body))); got != want {
		t.Fatalf("SignCCH = %s", got)
	}
	plain := `{"messages":[{"content":"cch=00000;"}]}`
	if got := string(SignCCH([]byte(plain))); got != plain {
		t.Fatalf("user text rewritten: %s", got)
	}
}

func TestFingerprint(t *testing.T) {
	for in, want := range map[string]string{
		"Hello, world! This is a test": "bef",
		"hi":                           "d7b",
		"abc😀efgh😀jklmnopqrstuvwxyz":   "c79",
	} {
		if got := fingerprint(in, "2.1.280"); got != want {
			t.Errorf("fingerprint(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestSessionID(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	s := &Service{DataDir: t.TempDir(), Now: func() time.Time { return now }}
	a := s.SessionID("thread-1")
	if s.SessionID("thread-1") != a || s.SessionID("thread-2") == a {
		t.Fatal("session ids not per key")
	}
	now = now.Add(29 * time.Minute)
	if s.SessionID("thread-1") != a {
		t.Fatal("expired inside the 30 min floor")
	}
	now = now.Add(301 * time.Minute)
	if s.SessionID("thread-1") == a {
		t.Fatal("kept past the 300 min ceiling")
	}
}

func TestDeviceID(t *testing.T) {
	dir := t.TempDir()
	s := &Service{DataDir: dir}
	id := s.DeviceID()
	if !deviceIDRE.MatchString(id) {
		t.Fatalf("id %q", id)
	}
	b, _ := os.ReadFile(filepath.Join(dir, deviceIDFileName))
	if string(b) != id {
		t.Fatalf("file %q", b)
	}
	if (&Service{DataDir: dir}).DeviceID() != id {
		t.Fatal("not reread")
	}
}

func TestCloak(t *testing.T) {
	dir := t.TempDir()
	s := &Service{DataDir: dir, FindCLI: func() string { return "" }}
	body := jsjson.NewObject()
	if err := body.UnmarshalJSON([]byte(`{"model":"claude-opus-5-5","max_tokens":10,"system":[{"type":"text","text":"rules"},{"type":"text","text":"You are Claude Code, custom."}],"messages":[{"role":"user","content":[{"type":"text","text":"Hello, world! This is a test"}]}],"metadata":{"x":1},"stream":true}`)); err != nil {
		t.Fatal(err)
	}
	out, headers := s.Cloak(body, "claude-opus-5-5", "thread-t1", true)
	b, _ := jsjson.Marshal(out)
	got := string(b)
	sid := s.SessionID("thread-t1")
	uid, _ := jsjson.Marshal(jsjson.Obj("device_id", s.DeviceID(), "account_uuid", "", "session_id", sid))
	wantUID, _ := jsjson.Marshal(string(uid))
	want := `{"model":"claude-opus-5-5","max_tokens":10,"system":[{"type":"text","text":"x-anthropic-billing-header: cc_version=` + cliVersionFloor + `.` + fingerprint("Hello, world! This is a test", cliVersionFloor) + `; cc_entrypoint=cli; cch=00000;"},{"type":"text","text":"You are Claude Code, custom."},{"type":"text","text":"rules"}],"messages":[{"role":"user","content":[{"type":"text","text":"Hello, world! This is a test"}]}],"metadata":{"x":1,"user_id":` + string(wantUID) + `},"stream":true}`
	if got != want {
		t.Fatalf("body\n got %s\nwant %s", got, want)
	}
	if b0, _ := jsjson.Marshal(body); strings.Contains(string(b0), "billing") {
		t.Fatal("input mutated")
	}
	hm := map[string]string{}
	for _, h := range headers {
		hm[h.Name] = h.Value
	}
	if hm["X-Claude-Code-Session-Id"] != sid || hm["Accept"] != "text/event-stream" || hm["x-app"] != "cli" ||
		hm["anthropic-beta"] != BetaHeader("claude-opus-5-5") || hm["user-agent"] != "claude-cli/"+cliVersionFloor+" (external, cli)" ||
		hm["X-Stainless-Timeout"] != "600" || len(headers) != 16 {
		t.Fatalf("headers %v", headers)
	}

	// A string system and no prefix: billing, the default prefix, the text.
	body = jsjson.Obj("system", "be brief", "messages", []any{})
	out, headers = s.Cloak(body, "claude-haiku-5-5", "alma-default", false)
	sys, _ := out.Get("system")
	sb, _ := jsjson.Marshal(sys)
	if !strings.Contains(string(sb), `"text":"You are Claude Code, Anthropic's official CLI for Claude.","cache_control":{"type":"ephemeral"}},{"type":"text","text":"be brief"}]`) {
		t.Fatalf("system %s", sb)
	}
	if headers[7].Value != "application/json" || !strings.HasPrefix(headers[2].Value, "oauth-2025-04-20") {
		t.Fatalf("headers %v", headers)
	}
}
