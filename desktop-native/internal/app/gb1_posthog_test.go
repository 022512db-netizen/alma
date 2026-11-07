package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// gb1Fake is a fake PostHog /batch/ endpoint.
type gb1Fake struct {
	srv     *httptest.Server
	mu      sync.Mutex
	hits    int
	batches [][]gb1PHEvent
	keys    []string
	status  int
}

func gb1NewFake(t *testing.T) *gb1Fake {
	f := &gb1Fake{status: 200}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		defer f.mu.Unlock()
		f.hits++
		if r.Method != http.MethodPost || r.URL.Path != "/batch/" {
			t.Errorf("request %s %s", r.Method, r.URL.Path)
		}
		var body struct {
			APIKey string       `json:"api_key"`
			Batch  []gb1PHEvent `json:"batch"`
			SentAt string       `json:"sent_at"`
		}
		if err := json.Unmarshal(b, &body); err != nil || body.SentAt == "" {
			t.Errorf("body %s: %v", b, err)
		}
		f.keys = append(f.keys, body.APIKey)
		f.batches = append(f.batches, body.Batch)
		w.WriteHeader(f.status)
		_, _ = w.Write([]byte(`{"status":1}`))
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *gb1Fake) events() []gb1PHEvent {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []gb1PHEvent
	for _, b := range f.batches {
		out = append(out, b...)
	}
	return out
}

func (f *gb1Fake) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hits
}

// gb1Sandbox points cvLocal and Electron's leveldb into a temp dir.
func gb1Sandbox(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	sLocal, sLS := cvLocalPath, gb1ElectronLSDir
	t.Cleanup(func() {
		cvLocalPath, gb1ElectronLSDir = sLocal, sLS
		cvLocal.loaded = false
	})
	cvLocalPath = func() string { return filepath.Join(dir, "native-local-storage.json") }
	gb1ElectronLSDir = func() string { return filepath.Join(dir, "electron-ls") }
	cvLocal.loaded = false
	return dir
}

func TestGb1NoKeyNoClient(t *testing.T) {
	gb1Sandbox(t)
	f := gb1NewFake(t)
	if p := gb1NewPH("", f.srv.URL, nil); p != nil {
		t.Fatal("a client without a key")
	}
	var p *gb1PH
	p.capture("x", nil, "", "") // nil-safe
	p.setConsent(true, "", "")
	p.flush(time.Second)
	t.Setenv("ALMA_POSTHOG_KEY", "")
	t.Setenv("ALMA_POSTHOG_HOST", f.srv.URL)
	if key, host := gb1PHConfig(); key != "" || host != f.srv.URL {
		t.Fatalf("config %q %q", key, host)
	}
	// No client: the hooks are no-ops.
	gb1MessageSent(nil, map[string]any{"userMessage": map[string]any{"role": "user"}})
	gb1ThreadCreated(nil, map[string]any{}, nil)
	time.Sleep(50 * time.Millisecond)
	if n := f.count(); n != 0 {
		t.Fatalf("%d requests without a key", n)
	}
	if _, ok := cvLocalGet("ph__posthog"); ok {
		t.Fatal("an identity persisted without a key")
	}
}

func TestGb1ConfigDefaults(t *testing.T) {
	t.Setenv("ALMA_POSTHOG_KEY", "")
	t.Setenv("ALMA_POSTHOG_HOST", "")
	sk, sh := gb1PHKey, gb1PHHost
	t.Cleanup(func() { gb1PHKey, gb1PHHost = sk, sh })
	gb1PHKey, gb1PHHost = "phc_build", ""
	if k, h := gb1PHConfig(); k != "phc_build" || h != gb1PHDefaultHost {
		t.Fatalf("%q %q", k, h)
	}
	gb1PHHost = "https://eu.i.posthog.com/"
	if _, h := gb1PHConfig(); h != "https://eu.i.posthog.com" {
		t.Fatal(h)
	}
}

func TestGb1Batching(t *testing.T) {
	gb1Sandbox(t)
	f := gb1NewFake(t)
	p := gb1NewPH("phc_test", f.srv.URL, &http.Client{})
	p.setConsent(true, "/", "w1")
	for i := 0; i < 119; i++ {
		p.capture("ev", map[string]any{"i": i, "skip": nil}, "/chat/t1", "w1")
	}
	p.flush(5 * time.Second)
	evs := f.events()
	if len(evs) != 120 {
		t.Fatalf("%d events", len(evs))
	}
	f.mu.Lock()
	for _, b := range f.batches {
		if len(b) > gb1PHBatchMax {
			t.Errorf("a batch of %d", len(b))
		}
	}
	for _, k := range f.keys {
		if k != "phc_test" {
			t.Errorf("api_key %q", k)
		}
	}
	f.mu.Unlock()
	if evs[0].Event != "$opt_in" {
		t.Fatalf("first %q", evs[0].Event)
	}
	e := evs[1]
	pr := e.Properties
	if e.Event != "ev" || e.UUID == "" || e.Timestamp == "" {
		t.Fatalf("%+v", e)
	}
	for _, k := range []string{"token", "distinct_id", "$device_id", "$session_id", "$window_id", "$os", "$lib", "$insert_id", "$time", "$timezone"} {
		if pr[k] == nil || pr[k] == "" {
			t.Errorf("no %s in %v", k, pr)
		}
	}
	if pr["$current_url"] != "/chat/t1" || pr["token"] != "phc_test" || pr["$process_person_profile"] != false {
		t.Errorf("props %v", pr)
	}
	if _, ok := pr["skip"]; ok {
		t.Error("a nil property was sent")
	}
	if pr["$session_id"] != evs[119].Properties["$session_id"] {
		t.Error("the session changed within a burst")
	}
	ids := map[string]bool{}
	for _, e := range evs {
		ids[e.UUID] = true
	}
	if len(ids) != len(evs) {
		t.Error("duplicate uuids")
	}
}

func TestGb1PendingThenOptIn(t *testing.T) {
	gb1Sandbox(t)
	f := gb1NewFake(t)
	p := gb1NewPH("phc_test", f.srv.URL, &http.Client{})
	p.capture("$pageview", map[string]any{"$current_url": "/"}, "/", "w")
	p.capture("thread_created", nil, "/", "w")
	p.flush(time.Second)
	if n := f.count(); n != 0 {
		t.Fatalf("%d requests before the preference was known", n)
	}
	p.setConsent(true, "/", "w")
	p.flush(5 * time.Second)
	var names []string
	for _, e := range f.events() {
		names = append(names, e.Event)
	}
	if strings.Join(names, ",") != "$opt_in,$pageview,thread_created" {
		t.Fatal(names)
	}
}

func TestGb1OptOut(t *testing.T) {
	gb1Sandbox(t)
	f := gb1NewFake(t)
	p := gb1NewPH("phc_test", f.srv.URL, &http.Client{})
	p.capture("$pageview", nil, "/", "w")
	p.setConsent(false, "/", "w") // analyticsEnabled: false at load
	p.capture("message_sent", nil, "/", "w")
	p.flush(time.Second)
	if n := f.count(); n != 0 {
		t.Fatalf("%d requests while opted out", n)
	}
	// Turned on in-session: $opt_in, then new events only.
	p.setConsent(true, "/", "w")
	p.capture("message_sent", nil, "/", "w")
	p.flush(5 * time.Second)
	// Off again drops what is queued.
	p.capture("generation_completed", nil, "/", "w")
	p.setConsent(false, "/", "w")
	p.flush(time.Second)
	var names []string
	for _, e := range f.events() {
		names = append(names, e.Event)
	}
	if strings.Join(names, ",") != "$opt_in,message_sent" {
		t.Fatal(names)
	}
}

func TestGb1FailureDrops(t *testing.T) {
	gb1Sandbox(t)
	f := gb1NewFake(t)
	f.status = 500
	p := gb1NewPH("phc_test", f.srv.URL, &http.Client{})
	p.setConsent(true, "/", "w")
	p.capture("a", nil, "/", "w")
	p.flush(5 * time.Second)
	n := f.count()
	p.flush(5 * time.Second)
	if f.count() != n || n == 0 {
		t.Fatalf("hits %d then %d: a failed batch was retried", n, f.count())
	}
	p.mu.Lock()
	q := len(p.queue)
	p.mu.Unlock()
	if q != 0 {
		t.Fatal("the failed batch stayed queued")
	}
	// A dead host: flush returns within its timeout.
	dead := gb1NewPH("phc_test", "http://127.0.0.1:1", &http.Client{})
	dead.setConsent(true, "/", "w")
	dead.capture("a", nil, "/", "w")
	start := time.Now()
	dead.flush(500 * time.Millisecond)
	if time.Since(start) > 2*time.Second {
		t.Fatal("flush blocked")
	}
}

func TestGb1QueueBounded(t *testing.T) {
	gb1Sandbox(t)
	p := &gb1PH{key: "k", now: time.Now, kick: make(chan struct{}, 1), static: map[string]any{}, blob: map[string]any{}, consent: gb1On}
	for i := 0; i < gb1PHQueueMax+50; i++ {
		p.capture("x", nil, "", "")
	}
	if len(p.queue) != gb1PHQueueMax {
		t.Fatal(len(p.queue))
	}
	p.consent = gb1Unknown
	p.queue = nil
	for i := 0; i < gb1PHPendingMax+50; i++ {
		p.capture("x", nil, "", "")
	}
	if len(p.pending) != gb1PHPendingMax {
		t.Fatal(len(p.pending))
	}
}

func TestGb1IdentityPersists(t *testing.T) {
	gb1Sandbox(t)
	f := gb1NewFake(t)
	a := gb1NewPH("phc_test", f.srv.URL, &http.Client{})
	if a.distinct == "" || a.distinct != a.device || len(a.distinct) != 36 || a.distinct[14] != '7' {
		t.Fatalf("id %q / %q", a.distinct, a.device)
	}
	a.capture("x", nil, "", "")
	cvLocal.loaded = false // a new launch
	b := gb1NewPH("phc_test", f.srv.URL, &http.Client{})
	if b.distinct != a.distinct {
		t.Fatalf("%q then %q", a.distinct, b.distinct)
	}
	if b.sesID != a.sesID {
		t.Fatal("the session did not carry over a quick relaunch")
	}
	v, _ := cvLocalGet("ph_phc_test_posthog")
	if !strings.Contains(v, a.distinct) || !strings.Contains(v, `"$sesid"`) {
		t.Fatal(v)
	}
}

func TestGb1SessionRollover(t *testing.T) {
	gb1Sandbox(t)
	p := gb1NewPH("phc_test", "http://127.0.0.1:1", &http.Client{})
	now := time.Now()
	p.now = func() time.Time { return now }
	p.capture("a", nil, "", "")
	s1 := p.sesID
	now = now.Add(29 * time.Minute)
	p.capture("b", nil, "", "")
	if p.sesID != s1 {
		t.Fatal("new session before 30 idle minutes")
	}
	now = now.Add(31 * time.Minute)
	p.capture("c", nil, "", "")
	if p.sesID == s1 {
		t.Fatal("same session after 31 idle minutes")
	}
	s2 := p.sesID
	for i := 0; i < 50; i++ { // active for 25h
		now = now.Add(30 * time.Minute)
		p.capture("d", nil, "", "")
	}
	if p.sesID == s2 {
		t.Fatal("a session longer than 24h")
	}
}

// gb1CopyFixture copies testdata/<name> (files stored with a .bin suffix,
// as the repo ignores *.log) into a leveldb directory.
func gb1CopyFixture(t *testing.T, name, dst string) {
	t.Helper()
	src := filepath.Join("testdata", name)
	ents, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		b, err := os.ReadFile(filepath.Join(src, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dst, strings.TrimSuffix(e.Name(), ".bin")), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// The fixtures are real Chromium leveldbs (Playwright's Chromium, a
// file:// page like packaged Electron, posthog-js's blob set by hand):
// gb1_ls_log has it in the write-ahead log; gb1_ls_ldb in a
// snappy-compressed table, later filler deletions in the log.
const gb1FixtureID = "0192f0c4-7a11-7cc0-9b5e-0123456789ab"

func TestGb1ElectronIdentity(t *testing.T) {
	for _, fx := range []string{"gb1_ls_log", "gb1_ls_ldb"} {
		t.Run(fx, func(t *testing.T) {
			dir := gb1Sandbox(t)
			gb1CopyFixture(t, fx, filepath.Join(dir, "electron-ls"))
			p := gb1NewPH("phc_gb1fixture", "http://127.0.0.1:1", &http.Client{})
			if p.distinct != gb1FixtureID || p.device != gb1FixtureID {
				t.Fatalf("distinct_id %q, $device_id %q", p.distinct, p.device)
			}
			if p.sesID != "0192f0c4-7a11-7cc0-9b5e-aaaaaaaaaaaa" {
				t.Fatalf("$sesid %q", p.sesID)
			}
			// Persisted natively, other blob fields kept.
			v, _ := cvLocalGet("ph_phc_gb1fixture_posthog")
			if !strings.Contains(v, gb1FixtureID) || !strings.Contains(v, `"$epp":true`) {
				t.Fatal(v)
			}
			// The fixture's session is long idle: the first event starts a new one.
			p.capture("x", nil, "", "")
			if p.sesID == "0192f0c4-7a11-7cc0-9b5e-aaaaaaaaaaaa" {
				t.Fatal("an idle Electron session was continued")
			}
			// Another key has no Electron identity: a fresh one.
			cvLocal.loaded = false
			q := gb1NewPH("phc_other", "http://127.0.0.1:1", &http.Client{})
			if q.distinct == gb1FixtureID || q.distinct == "" {
				t.Fatal(q.distinct)
			}
		})
	}
}

// z1's one-time localStorage import puts the blob in cvLocal first.
func TestGb1ElectronIdentityViaZ1(t *testing.T) {
	dir := gb1Sandbox(t)
	ls := filepath.Join(dir, "old-ls")
	gb1CopyFixture(t, "gb1_ls_ldb", ls)
	z1ImportLocalStorage(ls)
	gb1ElectronLSDir = func() string { return "" } // only cvLocal
	p := gb1NewPH("phc_gb1fixture", "http://127.0.0.1:1", &http.Client{})
	if p.distinct != gb1FixtureID {
		t.Fatal(p.distinct)
	}
}

func TestGb1MessageSentProps(t *testing.T) {
	text := "héllo"
	pr := gb1MessageSentProps(map[string]any{
		"threadId": "t1",
		"tools":    []string{"__auto__"},
		"model":    "openrouter:openai/gpt-5:free",
		"userMessage": map[string]any{"role": "user", "parts": []map[string]any{
			{"type": "text", "text": text}, {"type": "text", "text": "ab"}, {"type": "file", "url": "data:"},
		}},
		"reasoningEffort": "high",
		"fromQuickChat":   true,
	})
	want := map[string]any{"thread_id": "t1", "has_attachments": true, "text_length": 7, "enabled_tools_count": 1,
		"from_quickchat": true, "reasoning_effort": "high", "provider_name": "openrouter", "model_name": "openai/gpt-5"}
	for k, v := range want {
		if pr[k] != v {
			t.Errorf("%s = %v, want %v", k, pr[k], v)
		}
	}
	if len(pr) != len(want) {
		t.Errorf("props %v", pr)
	}
	// No new user message: retries and regenerations are not message_sent.
	if gb1MessageSentProps(map[string]any{"threadId": "t1", "userMessage": nil, "regenerate": true}) != nil {
		t.Error("a regenerate counted")
	}
	pr = gb1MessageSentProps(map[string]any{"threadId": "t1", "userMessage": map[string]any{"role": "user", "parts": []any{}}})
	if pr["enabled_tools_count"] != 0 || pr["from_quickchat"] != false || pr["has_attachments"] != false {
		t.Error(pr)
	}
	if _, ok := pr["provider_name"]; ok {
		t.Error("provider_name without a model")
	}
}

func TestGb1Path(t *testing.T) {
	for in, want := range map[string]string{"": "/", "abc": "/chat/abc", "/team": "/team", "/agents/h/p": "/agents/h/p", "/date/today": "/date/today"} {
		if got := gb1Path(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}

func TestGb1UUIDv7(t *testing.T) {
	at := time.UnixMilli(0x0192f0c47a11)
	u := gb1UUIDv7At(at)
	if !strings.HasPrefix(u, "0192f0c4-7a11-7") || len(u) != 36 || !strings.ContainsAny(u[19:20], "89ab") {
		t.Fatal(u)
	}
	if len(gb1RandID()) != 16 {
		t.Fatal("insert id")
	}
}
