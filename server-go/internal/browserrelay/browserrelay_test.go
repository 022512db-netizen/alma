package browserrelay

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/router"
)

func TestConfig(t *testing.T) {
	for _, withAnswer := range []bool{false, true} {
		reg := router.New("")
		var answer func(http.ResponseWriter, *http.Request)
		if withAnswer {
			answer = func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("token")) }
		}
		Register(reg, answer)
		do := func(body string, origins ...string) (*httptest.ResponseRecorder, error) {
			req := httptest.NewRequest("GET", "/api/browser-relay/config", strings.NewReader(body))
			if body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			for _, o := range origins {
				req.Header.Add("Origin", o)
			}
			w := httptest.NewRecorder()
			return w, reg.Lookup(req).Handler(w, req, []byte(body), false)
		}
		for _, origins := range [][]string{{"https://evil.example"}, {"null"}, {"a", "b"}, {"", "https://x"}} {
			w, err := do("", origins...)
			if err != nil || w.Code != 403 || w.Body.String() != `{"error":"forbidden"}` {
				t.Fatal(origins, err, w.Code, w.Body)
			}
		}
		for _, origins := range [][]string{nil, {""}, {"chrome-extension://abc"}, {"chrome-extension://abc", "https://x"}} {
			w, err := do("", origins...)
			if withAnswer {
				if err != nil || w.Body.String() != "token" {
					t.Fatal(origins, err, w.Body)
				}
			} else if !errors.Is(err, httpx.ErrDefer) || w.Body.Len() != 0 {
				t.Fatal(origins, err)
			}
		}
		// A body express.json rejects is Node's to answer.
		if _, err := do("{bad"); !errors.Is(err, httpx.ErrDefer) {
			t.Fatal(err)
		}
		if w, err := do(`{"a":1}`, "https://evil.example"); err != nil || w.Code != 403 {
			t.Fatal(err)
		}
	}
}
