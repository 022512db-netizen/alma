package discordbridge

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestStarterTextQuotesTheParentMessage(t *testing.T) {
	r, _ := jsonx.AsObject(parse(t, `{"id":"9","content":"the release notes","author":{"id":"5","username":"amy","global_name":"Amy"}}`))
	attached := false
	got := starterText(r, "1", "[From: Bo] summarise the message above", func() { attached = true })
	want := `[This thread was started from Amy's message in the parent channel: "the release notes"] [From: Bo] summarise the message above`
	if got != want {
		t.Fatalf("got %q", got)
	}
	if !attached {
		t.Fatal("the starter's files were not taken")
	}
}

func TestStarterTextFromTheBotAndEmpty(t *testing.T) {
	r, _ := jsonx.AsObject(parse(t, `{"id":"9","content":"hi","author":{"id":"1","username":"alma"}}`))
	if got := starterText(r, "1", "x", func() {}); !strings.Contains(got, "started from your message") {
		t.Fatalf("got %q", got)
	}
	e, _ := jsonx.AsObject(parse(t, `{"id":"9","content":"","author":{"id":"5","username":"amy"}}`))
	if got := starterText(e, "1", "x", func() {}); got != "x" {
		t.Fatalf("an empty starter changed the text: %q", got)
	}
}

func parse(t *testing.T, s string) any {
	t.Helper()
	v, err := jsonx.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return v
}
