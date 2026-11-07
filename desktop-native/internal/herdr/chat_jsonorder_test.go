package herdr

import "testing"

func TestChatJSONOrder(t *testing.T) {
	v, err := ChatDecodeJSON([]byte(`{"id":"1","name":"Grep","input":{"pattern":"a<b","path":"src","opts":{"z":1,"a":[]}},"meta":{"b":1,"a":2}}`))
	if err != nil {
		t.Fatal(err)
	}
	m := v.(map[string]any)
	if _, ok := m[ChatKeyOrder]; ok {
		t.Fatal("order key outside a tool input")
	}
	if _, ok := m["meta"].(map[string]any)[ChatKeyOrder]; ok {
		t.Fatal("order key outside a tool input")
	}
	got := ChatJSONIndent(m["input"])
	want := "{\n  \"pattern\": \"a<b\",\n  \"path\": \"src\",\n  \"opts\": {\n    \"z\": 1,\n    \"a\": []\n  }\n}"
	if got != want {
		t.Fatalf("got %s", got)
	}
	if _, err := ChatDecodeJSON([]byte(`{} x`)); err == nil {
		t.Fatal("trailing data accepted")
	}
}
