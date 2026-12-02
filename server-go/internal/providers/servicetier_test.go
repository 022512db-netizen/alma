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

func TestHintsMarkGatewayImageModels(t *testing.T) {
	for in, want := range map[string]string{
		`{"id":"aihubmix/gpt-image-2","kind":"image","modalities":{"input":["text","image"],"output":["image"]}}`: `{"imageOutput":true}`,
		`{"id":"x","output_modalities":["text","image"]}`:                                                         `{"imageOutput":true}`,
		`{"id":"auto/gpt-6-sol","modalities":{"input":["text","image"]}}`:                                         `{}`,
	} {
		item, _ := jsonx.AsObject(mustParse(t, in))
		if got := jsonx.MarshalString(applyGatewayModelHints(jsonx.NewObject(), item)); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

func TestGatewayListHeadersAskMagpieOnly(t *testing.T) {
	row := func(id string) *jsonx.Object { o := jsonx.NewObject(); o.Set("id", id); return o }
	if h := gatewayListHeaders(row("magpie"), "", ""); len(h) != 1 || h[0].Name != MagpieDrawersHeader {
		t.Fatalf("preset: %v", h)
	}
	if h := gatewayListHeaders(row("p1"), "", "http://127.0.0.1:3425/v1"); len(h) != 1 {
		t.Fatalf("local gateway: %v", h)
	}
	if h := gatewayListHeaders(row("p2"), "sk-magpie-abc", "https://mac.lan:3425/v1"); len(h) != 1 {
		t.Fatalf("gateway key: %v", h)
	}
	if h := gatewayListHeaders(row("openai"), "sk-proj-x", "https://api.openai.com/v1"); h != nil {
		t.Fatalf("openai: %v", h)
	}
}
