package debugsrv

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLoopback(t *testing.T) {
	for addr, want := range map[string]bool{
		"127.0.0.1:6061": true,
		"localhost:0":    true,
		"[::1]:6061":     true,
		"0.0.0.0:6061":   false,
		":6061":          false,
		"10.0.0.2:6061":  false,
		"example.com:80": false,
		"127.0.0.1":      false,
	} {
		if got := Loopback(addr); got != want {
			t.Errorf("Loopback(%q) = %v, want %v", addr, got, want)
		}
	}
}

func TestMem(t *testing.T) {
	rec := httptest.NewRecorder()
	Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/debug/mem", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"/gc/heap/live:bytes"`) || !strings.Contains(rec.Body.String(), `"threads"`) {
		t.Fatalf("GET /debug/mem = %d %s", rec.Code, rec.Body.String())
	}
}
