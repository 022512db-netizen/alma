package acphost

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestUserContextWindow(t *testing.T) {
	v, err := jsonx.Parse([]byte(`{"availableModels":[{"id":"sonnet"},{"id":"opus","capabilityOverrides":{"contextWindow":200000}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	p, _ := jsonx.AsObject(v)
	if n := userContextWindow(p, "opus"); n != 200000 {
		t.Fatalf("opus %d", n)
	}
	if n := userContextWindow(p, "sonnet"); n != 0 {
		t.Fatalf("sonnet %d", n)
	}
	if n := userContextWindow(p, "haiku"); n != 0 {
		t.Fatalf("haiku %d", n)
	}
}
