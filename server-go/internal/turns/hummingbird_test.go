package turns

import (
	"encoding/json"
	"strings"
	"testing"
)

func hbRender(t *testing.T, ctx string) (string, error) {
	t.Helper()
	var v struct {
		FrontApp  any `json:"frontApp"`
		Traversal any `json:"traversal"`
	}
	if err := json.Unmarshal([]byte(ctx), &v); err != nil {
		t.Fatal(err)
	}
	return RenderHummingbirdContext(v.FrontApp, v.Traversal)
}

func TestRenderHummingbirdContext(t *testing.T) {
	got, err := hbRender(t, `{"frontApp":{"appName":"A&\"<>","bundleId":"","windowTitle":"W","url":"u","focusedElement":{"textSelection":" <sel> "}},"traversal":{"content":"x & y"}}`)
	want := "<front-app name=\"A&amp;&quot;&lt;&gt;\" window=\"W\" url=\"u\"/>\n<text-selection> &lt;sel&gt; </text-selection>\n<context>\nx &amp; y\n</context>"
	if err != nil || got != want {
		t.Fatalf("got %q, %v", got, err)
	}
	if got, err := hbRender(t, `{"frontApp":"str","traversal":{"content":""}}`); err != nil || got != "" {
		t.Fatalf("empty: %q %v", got, err)
	}
	long := strings.Repeat("a", 1600)
	got, _ = hbRender(t, `{"frontApp":{"focusedElement":{"textSelection":"`+long+`"}}}`)
	if got != "<text-selection>"+long[:1500]+"…</text-selection>" {
		t.Fatalf("cut: %q", got)
	}
	for name, ctx := range map[string]string{
		"number name": `{"frontApp":{"appName":5}}`,
		"object sel":  `{"frontApp":{"focusedElement":{"textSelection":{}}}}`,
		"number body": `{"traversal":{"content":1}}`,
		"cut pair":    `{"frontApp":{"focusedElement":{"textSelection":"` + strings.Repeat("a", 1499) + `😀b"}}}`,
	} {
		if _, err := hbRender(t, ctx); err == nil {
			t.Errorf("%s: no fallback", name)
		}
	}
}

func TestHummingbirdChildEnv(t *testing.T) {
	if env := HummingbirdChildEnv(nil, "http://x"); len(env) != 1 || env[0] != HummingbirdEnv+"=http://x" {
		t.Fatalf("env %v", env)
	}
	t.Setenv("ALMA_NODE_TURN_HUMMINGBIRD", "1")
	if env := HummingbirdChildEnv(nil, "http://x"); len(env) != 0 {
		t.Fatalf("kill switch env %v", env)
	}
}
