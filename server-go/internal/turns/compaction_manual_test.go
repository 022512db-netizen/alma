package turns

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestServeCompactManualRefuses(t *testing.T) {
	serve := func(body string) string {
		w := httptest.NewRecorder()
		(&Runner{}).ServeCompactManual(w, httptest.NewRequest("POST", CompactManualPath, strings.NewReader(body)))
		return w.Body.String()
	}
	for name, body := range map[string]string{
		"no model factory": `{"threadId":"t","input":{}}`,
		"no thread":        `{"input":{}}`,
		"not json":         `{`,
	} {
		if got := serve(body); got != `{"node":true}` {
			t.Errorf("%s: %q", name, got)
		}
	}
	for _, env := range []string{"ALMA_NODE_COMPACT_MANUAL", "ALMA_NODE_COMPACT"} {
		t.Run(env, func(t *testing.T) {
			t.Setenv(env, "1")
			if CompactManualEnabled() {
				t.Fatal("kill switch")
			}
			if got := serve(`{"threadId":"t","input":{}}`); got != `{"node":true}` {
				t.Fatalf("%q", got)
			}
		})
	}
}

func TestCompactManualChildEnv(t *testing.T) {
	env := []string{"A=1", CompactManualEnv + "=stale"}
	got := CompactManualChildEnv(env, true, "http://127.0.0.1:1")
	if strings.Join(got, " ") != "A=1 "+CompactManualEnv+"=http://127.0.0.1:1" {
		t.Fatalf("goTurns: %v", got)
	}
	if got := CompactManualChildEnv(env, false, "u"); strings.Join(got, " ") != "A=1" {
		t.Fatalf("node turns: %v", got)
	}
	t.Setenv("ALMA_NODE_COMPACT_MANUAL", "1")
	if got := CompactManualChildEnv(env, true, "u"); strings.Join(got, " ") != "A=1" {
		t.Fatalf("kill switch: %v", got)
	}
	if env[1] != CompactManualEnv+"=stale" {
		t.Fatal("the input is not modified")
	}
}
