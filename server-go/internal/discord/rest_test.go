package discord

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestGenerateRouteData(t *testing.T) {
	now := time.UnixMilli(discordEpoch + 400*24*3600*1000)
	recent := uint64(399*24*3600*1000) << 22 // a day old
	old := uint64(300*24*3600*1000) << 22    // 100 days old
	cases := []struct {
		endpoint, method, major, bucket string
	}{
		{"/channels/123456789012345678/messages", "POST", "123456789012345678", "/channels/:id/messages"},
		{"/guilds/123456789012345678/members/223456789012345678", "GET", "123456789012345678", "/guilds/:id/members/:id"},
		{"/users/@me", "GET", "global", "/users/@me"},
		{"/gateway/bot", "GET", "global", "/gateway/bot"},
		{"/channels/123456789012345678/messages/223456789012345678/reactions/%F0%9F%91%8D/@me", "PUT", "123456789012345678", "/channels/:id/messages/:id/reactions/:reaction"},
		{"/webhooks/123456789012345678/tok-en/messages/@original", "PATCH", "123456789012345678/tok-en", "/webhooks/:id/tok-en/messages/@original"},
		{"/interactions/123456789012345678/tok/callback", "POST", "burst", "/interactions/:id/:token/callback"},
		{"/channels/123456789012345678/messages/" + itoa(recent), "DELETE", "123456789012345678", "/channels/:id/messages/:id"},
		{"/channels/123456789012345678/messages/" + itoa(old), "DELETE", "123456789012345678", "/channels/:id/messages/:id/Delete Old Message"},
	}
	for _, c := range cases {
		r := generateRouteData(c.endpoint, c.method, now)
		if r.majorParameter != c.major || r.bucketRoute != c.bucket {
			t.Errorf("%s %s: got (%q, %q), want (%q, %q)", c.method, c.endpoint, r.majorParameter, r.bucketRoute, c.major, c.bucket)
		}
	}
}

func itoa(n uint64) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

func TestHasSublimit(t *testing.T) {
	if hasSublimit("/channels/:id", []byte(`{"name":"x"}`), "PATCH") != true ||
		hasSublimit("/channels/:id", []byte(`{"nsfw":true}`), "PATCH") != false ||
		hasSublimit("/channels/:id", []byte(`{"name":"x"}`), "GET") != false ||
		hasSublimit("/channels/:id", nil, "PATCH") != false ||
		hasSublimit("/channels/:id/messages", nil, "POST") != true {
		t.Fatal("hasSublimit")
	}
}

// restRT is a runtime whose REST calls go to srv.
func restRT(t *testing.T) *Runtime {
	rt := New(Config{HTTP: http.DefaultClient, Logf: t.Logf})
	t.Cleanup(rt.Close)
	return rt
}

func do(t *testing.T, rt *Runtime, srv *httptest.Server, method, route string, timeout time.Duration) (*restResult, error) {
	t.Helper()
	req := &restRequest{method: method, url: srv.URL + "/api/v10" + route, timeout: timeout,
		headers: [][2]string{{"Authorization", "Bot tok"}, {"User-Agent", "DiscordBot (https://discord.js.org, 2.6.0) Node.js/v22"}}}
	req.fullRoute = route
	return rt.rest("t").queue(context.Background(), req)
}

func TestBucketWaitsForReset(t *testing.T) {
	var times []time.Time
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		times = append(times, time.Now())
		mu.Unlock()
		w.Header().Set("X-RateLimit-Limit", "1")
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Reset-After", "0.2")
		w.Header().Set("X-RateLimit-Bucket", "abc")
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	rt := restRT(t)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if res, err := do(t, rt, srv, "POST", "/channels/123456789012345678/messages", 15*time.Second); err != nil || res.status != 200 {
				t.Errorf("res %v err %v", res, err)
			}
		}()
	}
	wg.Wait()
	mu.Lock()
	defer mu.Unlock()
	if len(times) != 2 {
		t.Fatalf("%d requests", len(times))
	}
	// reset = 200ms + offset, waited reset + offset - now.
	if gap := times[1].Sub(times[0]); gap < 250*time.Millisecond {
		t.Fatalf("second request %v after the first, want ≥ 300ms", gap)
	}
	if rt.rest("t").hashes["POST:/channels/:id/messages"] != "abc" {
		t.Fatalf("hash not learned: %v", rt.rest("t").hashes)
	}
}

func TestTooManyRequestsRetried(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			w.Header().Set("Retry-After", "0.1")
			w.Header().Set("X-RateLimit-Scope", "user")
			w.WriteHeader(429)
			w.Write([]byte(`{"message":"You are being rate limited.","retry_after":0.1,"global":false}`))
			return
		}
		w.Write([]byte(`{"id":"1"}`))
	}))
	defer srv.Close()
	rt := restRT(t)
	start := time.Now()
	res, err := do(t, rt, srv, "POST", "/channels/123456789012345678/messages", 15*time.Second)
	if err != nil || res.status != 200 || string(res.body) != `{"id":"1"}` {
		t.Fatalf("res %v err %v", res, err)
	}
	if n.Load() != 2 || time.Since(start) < 140*time.Millisecond {
		t.Fatalf("%d requests in %v", n.Load(), time.Since(start))
	}
}

func TestGlobalLimitAcrossBuckets(t *testing.T) {
	var n atomic.Int32
	var second atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch n.Add(1) {
		case 1:
			w.Header().Set("Retry-After", "0.2")
			w.Header().Set("X-RateLimit-Global", "true")
			w.WriteHeader(429)
			return
		case 2:
			second.Store(time.Now().UnixNano())
		}
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	rt := restRT(t)
	start := time.Now()
	go do(t, rt, srv, "GET", "/users/@me", 15*time.Second)
	time.Sleep(50 * time.Millisecond)
	// Another bucket waits for the global reset too.
	if _, err := do(t, rt, srv, "GET", "/guilds/123456789012345678", 15*time.Second); err != nil {
		t.Fatal(err)
	}
	if at := time.Unix(0, second.Load()).Sub(start); at < 240*time.Millisecond {
		t.Fatalf("second request at %v, want after the global 250ms", at)
	}
}

func TestServerErrorRetriedThenReturned(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		w.WriteHeader(502)
	}))
	defer srv.Close()
	res, err := do(t, restRT(t), srv, "GET", "/users/@me", 15*time.Second)
	if err != nil || res.status != 502 {
		t.Fatalf("res %v err %v", res, err)
	}
	if n.Load() != 1+restRetries {
		t.Fatalf("%d attempts, want %d", n.Load(), 1+restRetries)
	}
}

func TestClientErrorNotRetried(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		w.WriteHeader(403)
		w.Write([]byte(`{"message":"Missing Access","code":50001}`))
	}))
	defer srv.Close()
	res, err := do(t, restRT(t), srv, "GET", "/users/@me", 15*time.Second)
	if err != nil || res.status != 403 || n.Load() != 1 {
		t.Fatalf("res %v err %v attempts %d", res, err, n.Load())
	}
}

func TestTimeoutRetriedThenAborted(t *testing.T) {
	var n atomic.Int32
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	_, err := do(t, restRT(t), srv, "GET", "/users/@me", 50*time.Millisecond)
	var re *restError
	if !errors.As(err, &re) || re.kind != "abort" {
		t.Fatalf("err %v", err)
	}
	if n.Load() != 1+restRetries {
		t.Fatalf("%d attempts", n.Load())
	}
}

func TestConnectionRefused(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	_, err := do(t, restRT(t), srv, "GET", "/users/@me", time.Second)
	var re *restError
	if !errors.As(err, &re) || re.kind != "net" || re.code != "ECONNREFUSED" {
		t.Fatalf("err %#v", err)
	}
}

func TestInteractionCallbackBurst(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		// A burst route ignores the bucket headers.
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Reset-After", "10")
		w.WriteHeader(204)
	}))
	defer srv.Close()
	rt := restRT(t)
	start := time.Now()
	for i := 0; i < 3; i++ {
		if res, err := do(t, rt, srv, "POST", "/interactions/123456789012345678/tok/callback", time.Second); err != nil || res.status != 204 {
			t.Fatalf("res %v err %v", res, err)
		}
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("burst route waited for a bucket")
	}
}

func TestServeWire(t *testing.T) {
	var gotAuth, gotUA, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotUA = r.Header.Get("Authorization"), r.Header.Get("User-Agent")
		b := make([]byte, 64)
		k, _ := r.Body.Read(b)
		gotBody = string(b[:k])
		w.Header().Set("X-RateLimit-Remaining", "4")
		w.Header().Set("X-RateLimit-Bucket", "b")
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Via", "1.1 mock")
		w.WriteHeader(201)
		w.Write([]byte(`{"ok":1}`))
	}))
	defer srv.Close()
	rt := New(Config{HTTP: &http.Client{Transport: rewrite{srv.URL}}, Logf: t.Logf})
	defer rt.Close()
	body := `{"content":"hi"}`
	r := httptest.NewRequest("POST", WirePath, strings.NewReader(body))
	r.Header.Set(hTarget, url.PathEscape(APIBase+"/v10/channels/123456789012345678/messages"))
	r.Header.Set(hHeaders, url.PathEscape(`[["Content-Type","application/json"],["User-Agent","DiscordBot (https://discord.js.org, 2.6.0) Node.js/v22"],["Authorization","Bot tok"]]`))
	r.Header.Set(hRest, "c1")
	w := httptest.NewRecorder()
	rt.ServeWire(w, r)
	if w.Header().Get(hWire) != "ok" || w.Code != 201 || w.Body.String() != `{"ok":1}` {
		t.Fatalf("wire %d %v %q", w.Code, w.Header(), w.Body.String())
	}
	if w.Header().Get("X-RateLimit-Remaining") != "" || w.Header().Get("Via") != "1.1 mock" {
		t.Fatalf("headers %v", w.Header())
	}
	if gotAuth != "Bot tok" || !strings.HasPrefix(gotUA, "DiscordBot") || gotBody != body {
		t.Fatalf("upstream saw %q %q %q", gotAuth, gotUA, gotBody)
	}
	// Only Discord's API.
	r = httptest.NewRequest("GET", WirePath, nil)
	r.Header.Set(hTarget, url.PathEscape("https://example.com/api/v10/x"))
	w = httptest.NewRecorder()
	rt.ServeWire(w, r)
	if w.Code != 400 {
		t.Fatalf("foreign target answered %d", w.Code)
	}
}

// rewrite sends every request to base (the mock), keeping the path.
type rewrite struct{ base string }

func (rw rewrite) RoundTrip(r *http.Request) (*http.Response, error) {
	u, _ := url.Parse(rw.base)
	r2 := r.Clone(r.Context())
	r2.URL.Scheme, r2.URL.Host, r2.Host = u.Scheme, u.Host, ""
	return http.DefaultTransport.RoundTrip(r2)
}

func TestFullRoute(t *testing.T) {
	u, _ := url.Parse("https://discord.com/api/v10/channels/1/messages?limit=5")
	if got := fullRoute(u); got != "/channels/1/messages" {
		t.Fatalf("fullRoute %q", got)
	}
}

// With ALMA_TEST_AUTH_BASE set (the contract suite), discord.com is never
// reached: the request goes to <base>/discord.com/api/….
func TestAuthBaseOverride(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.EscapedPath()
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	t.Setenv("ALMA_TEST_AUTH_BASE", srv.URL)
	rt := restRT(t)
	req := &restRequest{method: "PUT", url: APIBase + "/v10/channels/1/messages/2/reactions/%F0%9F%91%8D/@me", timeout: 5 * time.Second}
	req.fullRoute = "/channels/1/messages/2/reactions/%F0%9F%91%8D/@me"
	if _, err := rt.rest("ab").queue(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/discord.com/api/v10/channels/1/messages/2/reactions/%F0%9F%91%8D/@me" {
		t.Fatalf("mock saw %q", gotPath)
	}
}
