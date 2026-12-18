package turns

import (
	"regexp"
	"testing"
)

func headerMap(t *testing.T, h []headerEntry) map[string]string {
	t.Helper()
	m, err := sdkHeaders(h)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// A Command Code provider sends the chat's id, a {{sessionId}} header is
// filled with it, and other providers are left alone (Discord: cgyy).
func TestWithSessionHeaders(t *testing.T) {
	cc := "https://api.commandcode.ai/provider/v1/"
	if got := headerMap(t, withSessionHeaders(nil, cc, "thread-1")); got["commandcode-session-id"] != "thread-1" || len(got) != 1 {
		t.Fatalf("auto: %v", got)
	}
	mine := parseCustomHeaders(`{"CommandCode-Session-Id":"mine"}`)
	if got := headerMap(t, withSessionHeaders(mine, cc, "t")); got["commandcode-session-id"] != "mine" {
		t.Fatalf("kept: %v", got)
	}
	ph := parseCustomHeaders(`{"X-Session":"{{sessionId}}","X-Thread":"alma-{{ threadId }}","Other":"x"}`)
	got := headerMap(t, withSessionHeaders(ph, "https://example.com/v1", "abc"))
	if got["x-session"] != "abc" || got["x-thread"] != "alma-abc" || got["other"] != "x" || len(got) != 3 {
		t.Fatalf("placeholders: %v", got)
	}
	if ph[0].value != "{{sessionId}}" {
		t.Fatal("the parsed headers were changed in place")
	}
	plain := parseCustomHeaders(`{"A":"b"}`)
	if got := withSessionHeaders(plain, "https://notcommandcode.ai/v1", "t"); len(got) != 1 {
		t.Fatalf("other provider: %v", got)
	}
	noChat := headerMap(t, withSessionHeaders(parseCustomHeaders(`{"X":"{{sessionId}}"}`), cc, ""))
	if !regexp.MustCompile(`^[0-9a-f-]{36}$`).MatchString(noChat["x"]) || noChat["commandcode-session-id"] != noChat["x"] {
		t.Fatalf("no chat: %v", noChat)
	}
}
