package providers

import (
	"strings"
	"testing"
)

// G400: a key field with several keys is saved in Go, as `a,b`.
func TestG400MultiKeySave(t *testing.T) {
	r := newRig(t)
	w, err := r.do(t, "POST", "/api/providers", `{"id":"m1","name":"Multi","type":"openai","apiKey":" sk-a \n\nsk-b,sk-a "}`)
	if err != nil || w.Code != 201 || !strings.Contains(w.Body.String(), `"apiKey":"sk-a,sk-b"`) {
		t.Fatalf("create: %v %d %s", err, w.Code, w.Body.String())
	}
	w, err = r.do(t, "PUT", "/api/providers/m1", `{"name":"Multi 2","apiKey":"sk-c\r\nsk-d"}`)
	if err != nil || w.Code != 200 || !strings.Contains(w.Body.String(), `"apiKey":"sk-c,sk-d"`) {
		t.Fatalf("update: %v %d %s", err, w.Code, w.Body.String())
	}
	var k string
	if err := r.db.QueryRow(`select api_key from providers where id = 'm1'`).Scan(&k); err != nil || k != "sk-c,sk-d" {
		t.Fatalf("stored %q %v", k, err)
	}
}
