package providers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// TestG359cSystemProxyTest: the "system" proxy test runs in Go, each
// request through the proxy resolved for its own origin.
func TestG359cSystemProxyTest(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.Host, "country.") {
			w.Write([]byte(`{"country":"jp"}`))
			return
		}
		w.Write([]byte("198.51.100.4\n"))
	}))
	defer up.Close()
	upAddr := strings.TrimPrefix(up.URL, "http://")
	addr, targets := connectProxy(t, upAddr)
	old := countryLookupBase
	countryLookupBase = "http://country.g359.invalid/"
	defer func() { countryLookupBase = old }()

	var mu sync.Mutex
	var asked []string
	s := &Service{ResolveSystemProxy: func(_ context.Context, target string) (string, error) {
		mu.Lock()
		asked = append(asked, target)
		mu.Unlock()
		if target == "http://ip.g359.invalid" {
			return "http://" + addr, nil
		}
		return "", nil // direct: the country lookup would fail to resolve
	}}
	reg := router.New("")
	s.RegisterProxyTest(reg)
	rec, err := routetest.Do(t, reg, "POST", "/api/settings/test-proxy",
		`{"proxy":{"enabled":true,"type":"system"},"url":"http://ip.g359.invalid/"}`)
	if err != nil {
		t.Fatal(err)
	}
	got := rec.Body.String()
	if !strings.Contains(got, `"ok":true`) || !strings.Contains(got, `"ip":"198.51.100.4"`) || strings.Contains(got, "countryCode") {
		t.Fatalf("body %s", got)
	}
	if tg := targets(); len(tg) != 1 || tg[0] != "ip.g359.invalid:80" {
		t.Fatalf("CONNECT targets %v", tg)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(asked) != 2 || asked[1] != "http://country.g359.invalid" {
		t.Fatalf("resolved %v", asked)
	}
}
