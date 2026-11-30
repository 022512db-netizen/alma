package providers

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestHintsTakeServiceTiers(t *testing.T) {
	item, _ := jsonx.AsObject(mustParse(t, `{"id":"auto/gpt-6.2-astra","service_tiers":[{"id":"priority"},"priority","flex"]}`))
	out := applyGatewayModelHints(jsonx.NewObject(), item)
	if got := string(jsonx.Marshal(out.Val("serviceTiers"))); got != `["priority","flex"]` {
		t.Fatalf("serviceTiers %s", got)
	}
}

func TestWithServiceTierPutsPriorityOnTheBody(t *testing.T) {
	req, _ := http.NewRequest("POST", "https://gw.example/v1/chat/completions", strings.NewReader(`{"model":"m","stream":true}`))
	req.Header.Set(hintServiceTier, "priority")
	out := withServiceTier(req)
	b, _ := io.ReadAll(out.Body)
	if string(b) != `{"model":"m","stream":true,"service_tier":"priority"}` || out.Header.Get(hintServiceTier) != "" || out.ContentLength != int64(len(b)) {
		t.Fatalf("body %s header %q len %d", b, out.Header.Get(hintServiceTier), out.ContentLength)
	}
	req, _ = http.NewRequest("POST", "https://gw.example/v1/chat/completions", strings.NewReader(`{"model":"m"}`))
	req.Header.Set(hintServiceTier, "default")
	out = withServiceTier(req)
	if b, _ := io.ReadAll(out.Body); string(b) != `{"model":"m"}` || out.Header.Get(hintServiceTier) != "" {
		t.Fatalf("default: body %s", b)
	}
}

func mustParse(t *testing.T, s string) any {
	t.Helper()
	v, err := jsonx.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return v
}
