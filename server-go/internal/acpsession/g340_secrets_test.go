package acpsession

import (
	"reflect"
	"strings"
	"testing"
)

// G340: acp-secrets-env.test.ts and the lifecycle cases of 737b96bb7.
func TestG340SecretsStamp(t *testing.T) {
	if AcpSecretsStamp(nil) != "" || AcpSecretsStamp(map[string]string{}) != "" {
		t.Fatal("no secrets: not empty")
	}
	base := AcpSecretsStamp(map[string]string{"GH_TOKEN": "old-value"})
	for _, env := range []map[string]string{
		{"GH_TOKEN": "new-value"},
		{"GH_TOKEN": "old-value", "NPM_TOKEN": "x"},
		{},
	} {
		if AcpSecretsStamp(env) == base {
			t.Errorf("%v: same stamp", env)
		}
	}
	if AcpSecretsStamp(map[string]string{"GH_TOKEN": "old-value"}) != base {
		t.Error("not stable")
	}
}

func TestG340RedactToolOutput(t *testing.T) {
	redact := func(s string) string { return strings.ReplaceAll(s, "s3cr3t-value", "[REDACTED:GH_TOKEN]") }
	if got := RedactToolOutput("token=s3cr3t-value", redact); got != "token=[REDACTED:GH_TOKEN]" {
		t.Fatalf("string: %v", got)
	}
	in := []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": "echo s3cr3t-value <&>"}}}
	want := []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": "echo [REDACTED:GH_TOKEN] <&>"}}}
	if got := RedactToolOutput(in, redact); !reflect.DeepEqual(got, want) {
		t.Fatalf("structured: %#v", got)
	}
	untouched := map[string]any{"stdout": "nothing here"}
	if got := RedactToolOutput(untouched, redact); !reflect.DeepEqual(got, untouched) {
		t.Fatalf("untouched: %#v", got)
	}
	if RedactToolOutput(nil, redact) != nil {
		t.Fatal("nil")
	}
}

func TestG340SessionSecrets(t *testing.T) {
	r := newRig(t)
	secrets := map[string]string{"GH_TOKEN": "s3cr3t-value", "ALMA_THREAD_ID": "mine"}
	r.m.d.SecretEnv = func() map[string]string {
		out := map[string]string{}
		for k, v := range secrets {
			out[k] = v
		}
		return out
	}
	s1 := r.session("t1")
	if len(r.spawns) != 1 {
		t.Fatalf("spawns %d", len(r.spawns))
	}
	env := r.spawns[0].Env
	if env["GH_TOKEN"] != "s3cr3t-value" {
		t.Fatalf("secret not in the launch env: %q", env["GH_TOKEN"])
	}
	if env["ALMA_THREAD_ID"] != "t1" {
		t.Fatalf("a secret overrode Alma's own var: %q", env["ALMA_THREAD_ID"])
	}
	// The same secrets: the agent is reused.
	if s := r.session("t1"); s != s1 || len(r.spawns) != 1 {
		t.Fatalf("not reused: %d spawns", len(r.spawns))
	}
	// A new value: replaced at the next turn.
	secrets["GH_TOKEN"] = "n3w-s3cr3t"
	s2 := r.session("t1")
	if s2 == s1 || len(r.spawns) != 2 || r.spawns[1].Env["GH_TOKEN"] != "n3w-s3cr3t" {
		t.Fatalf("not replaced: %d spawns", len(r.spawns))
	}
	if got := r.disposedKeys(); len(got) != 1 || got[0] != s1.Key {
		t.Fatalf("disposed %v", got)
	}
	// Removed: replaced again, and gone from the env.
	delete(secrets, "GH_TOKEN")
	r.session("t1")
	if len(r.spawns) != 3 {
		t.Fatalf("removal: %d spawns", len(r.spawns))
	}
	if _, ok := r.spawns[2].Env["GH_TOKEN"]; ok {
		t.Fatal("removed secret still in the env")
	}
}

func TestG340ToolOutputRedacted(t *testing.T) {
	r := newUpdRig(t)
	r.m.d.Redact = func(s string) string { return strings.ReplaceAll(s, "s3cr3t-value", "[REDACTED:GH_TOKEN]") }
	r.m.observeUpdate(r.s, r.h, jobj(t, `{"sessionId":"s1","update":{"sessionUpdate":"tool_call_update","toolCallId":"c1","title":"Bash","status":"completed","rawOutput":{"stdout":"token s3cr3t-value"}}}`))
	r.m.observeUpdate(r.s, r.h, jobj(t, `{"sessionId":"s1","update":{"sessionUpdate":"tool_call_update","toolCallId":"c2","title":"Bash","status":"completed","content":"plain s3cr3t-value"}}`))
	if len(r.results) != 2 {
		t.Fatalf("results %d", len(r.results))
	}
	if got, _ := r.results[0].Output.(map[string]any); got["stdout"] != "token [REDACTED:GH_TOKEN]" {
		t.Fatalf("rawOutput: %#v", r.results[0].Output)
	}
	if r.results[1].Output != "plain [REDACTED:GH_TOKEN]" {
		t.Fatalf("content: %#v", r.results[1].Output)
	}
}
