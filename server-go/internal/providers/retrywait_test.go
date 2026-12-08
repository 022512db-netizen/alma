package providers

import (
	"net/http"
	"testing"
	"time"
)

// GitHub alma-releases#919 (Discord: ziop): a 429 backs off long enough to
// reach past a rate-limit window, and a Retry-After is waited out.
func TestRetryWait(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	h := func(kv ...string) http.Header {
		out := http.Header{}
		for i := 0; i < len(kv); i += 2 {
			out.Set(kv[i], kv[i+1])
		}
		return out
	}
	cases := []struct {
		name    string
		attempt int
		status  int
		h       http.Header
		want    time.Duration
		ok      bool
	}{
		{"network error", 0, 0, nil, 250 * time.Millisecond, true},
		{"5xx capped", 9, 503, nil, 5 * time.Second, true},
		{"429 first", 0, 429, nil, time.Second, true},
		{"429 capped", 9, 429, nil, 30 * time.Second, true},
		{"seconds", 0, 429, h("Retry-After", "20"), 20 * time.Second, true},
		{"ms", 0, 503, h("Retry-After-Ms", "1500"), 1500 * time.Millisecond, true},
		{"shorter than backoff", 3, 429, h("Retry-After", "1"), 8 * time.Second, true},
		{"date", 0, 429, h("Retry-After", now.Add(45*time.Second).Format(http.TimeFormat)), 45 * time.Second, true},
		{"past date", 0, 429, h("Retry-After", now.Add(-time.Minute).Format(http.TimeFormat)), time.Second, true},
		{"garbage", 0, 429, h("Retry-After", "soon"), time.Second, true},
		{"quota", 0, 429, h("Retry-After", "3600"), 0, false},
	}
	for _, c := range cases {
		got, ok := retryWait(c.attempt, c.status, c.h, now)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: retryWait = %v, %v; want %v, %v", c.name, got, ok, c.want, c.ok)
		}
	}
}
