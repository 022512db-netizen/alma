package nodebridge

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// G202i: the native app's graphical session goes to Node with its host.
func TestG202iCaptureHostSession(t *testing.T) {
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, r.URL.Path+" "+string(b))
		_, _ = w.Write([]byte(`{"ok":true,"error":null}`))
	}))
	defer srv.Close()
	c := New(func() string { return strings.TrimPrefix(srv.URL, "http://") }, "s")
	ctx := context.Background()
	if err := c.CaptureHost(ctx, "set", "http://127.0.0.1:9", "tok", map[string]string{"XAUTHORITY": "/x", "DISPLAY": ":1"}); err != nil {
		t.Fatal(err)
	}
	if err := c.CaptureHost(ctx, "drop", "http://127.0.0.1:9", "tok", nil); err != nil {
		t.Fatal(err)
	}
	if err := c.CaptureHost(ctx, "nope", "", "", nil); err == nil {
		t.Fatal("unknown op")
	}
	want := []string{
		`/__alma_go/capture-host {"op":"set","url":"http://127.0.0.1:9","token":"tok","session":{"DISPLAY":":1","XAUTHORITY":"/x"}}`,
		`/__alma_go/capture-host {"op":"drop","url":"http://127.0.0.1:9","token":"tok"}`,
	}
	if len(bodies) != 2 || bodies[0] != want[0] || bodies[1] != want[1] {
		t.Fatal(bodies)
	}
}
