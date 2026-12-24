package health

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReadyG18(t *testing.T) {
	no := func() bool { return false }
	yes := func() bool { return true }
	for _, k := range []string{"ALMA_NODE_GEN_HEALTH", "ALMA_NODE_GEN_OWNER", "ALMA_NODE_GEN_REGISTRY"} {
		t.Setenv(k, "")
	}
	if !Ready(no, yes)() || !Ready(yes, no)() || Ready(no, no)() {
		t.Fatal("go readiness: node up or database open")
	}
	for _, k := range []string{"ALMA_NODE_GEN_HEALTH", "ALMA_NODE_GEN_OWNER", "ALMA_NODE_GEN_REGISTRY"} {
		t.Run(k, func(t *testing.T) {
			t.Setenv(k, "1")
			if Ready(no, yes)() || !Ready(yes, no)() {
				t.Fatal("kill switch: the Node child alone")
			}
		})
	}
}

func TestGetStartingBytes(t *testing.T) {
	s := &Service{Ready: func() bool { return false }}
	w := httptest.NewRecorder()
	if err := s.Get(w, httptest.NewRequest(http.MethodGet, "/api/health", nil), nil, false); err != nil {
		t.Fatal(err)
	}
	if w.Code != 503 || strings.TrimSpace(w.Body.String()) != `{"status":"starting"}` {
		t.Fatalf("%d %q", w.Code, w.Body.String())
	}
}

func TestGetSaysNoDisplay(t *testing.T) {
	for _, headless := range []func() bool{nil, func() bool { return false }, func() bool { return true }} {
		s := &Service{Headless: headless}
		w := httptest.NewRecorder()
		if err := s.Get(w, httptest.NewRequest(http.MethodGet, "/api/health", nil), nil, false); err != nil {
			t.Fatal(err)
		}
		if got, want := strings.Contains(w.Body.String(), `"display":false`), headless != nil && headless(); got != want {
			t.Fatalf("display:false said %v, want %v: %s", got, want, w.Body.String())
		}
	}
}
