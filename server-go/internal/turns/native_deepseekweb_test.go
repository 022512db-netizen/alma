package turns

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/providers"
)

// G268 tests: deepSeekPost is faked; nothing dials DeepSeek or the web, and
// the keys are made up.

type g268Req struct {
	url, auth string
	body      *jsjson.Object
}

// g268Fake replaces deepSeekPost with answer and records the requests.
func g268Fake(t *testing.T, answer func(ctx context.Context, url string, body *jsjson.Object) (*providers.FetchResult, error)) *[]g268Req {
	t.Helper()
	var reqs []g268Req
	old := deepSeekPost
	deepSeekPost = func(ctx context.Context, _ func() *sql.DB, url string, headers []providers.Header, body []byte) (*providers.FetchResult, error) {
		v, err := jsjson.Decode(body)
		if err != nil {
			t.Fatalf("body %s: %v", body, err)
		}
		r := g268Req{url: url, body: v.(*jsjson.Object)}
		for _, h := range headers {
			if h.Name == "Authorization" {
				r.auth = h.Value
			}
		}
		reqs = append(reqs, r)
		return answer(ctx, url, r.body)
	}
	t.Cleanup(func() { deepSeekPost = old })
	return &reqs
}

func g268Res(status int, body string) *providers.FetchResult {
	return &providers.FetchResult{Status: status, Body: []byte(body)}
}

const g268Settings = `{"webSearch":{"engine":"deepseek"}}`

// g268DB is a settings DB with a providers table holding rows.
func g268DB(t *testing.T, settings string, rows ...[]any) func() *sql.DB {
	t.Helper()
	dbf := g267DB(t, settings)
	if _, err := dbf().Exec(`CREATE TABLE providers (id TEXT, type TEXT NOT NULL, enabled INTEGER, api_key TEXT, base_url TEXT, created_at INTEGER)`); err != nil {
		t.Fatal(err)
	}
	for i, r := range rows {
		if _, err := dbf().Exec(`INSERT INTO providers (id, type, enabled, api_key, base_url, created_at) VALUES (?, ?, ?, ?, ?, ?)`, append([]any{i}, r...)...); err != nil {
			t.Fatal(err)
		}
	}
	return dbf
}

func TestG268Base(t *testing.T) {
	for in, want := range map[string]string{
		"":                                       "https://api.deepseek.com",
		"   ":                                    "https://api.deepseek.com",
		"https://api.deepseek.com/anthropic":     "https://api.deepseek.com",
		" https://proxy.example.invalid/V1// ":   "https://proxy.example.invalid",
		"https://proxy.example.invalid/x/v1/":    "https://proxy.example.invalid/x",
		"https://proxy.example.invalid/v2":       "https://proxy.example.invalid/v2",
		"/v1":                                    "https://api.deepseek.com",
		"https://proxy.example.invalid/v1/v1":    "https://proxy.example.invalid/v1",
		"https://proxy.example.invalid/beta/v1/": "https://proxy.example.invalid/beta",
	} {
		if got := deepSeekWebBase(in); got != want {
			t.Errorf("deepSeekWebBase(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestG268Config(t *testing.T) {
	ctx := context.Background()
	// Newest first: the disabled one and the keyless one are skipped.
	dbf := g268DB(t, g268Settings,
		[]any{"deepseek", 1, "made-up-old", "", 1},
		[]any{"deepseek", 1, " made-up-a , made-up-b ", "https://proxy.example.invalid/v1", 3},
		[]any{"deepseek", 0, "made-up-off", "", 5},
		[]any{"deepseek", 1, "", "", 4},
		[]any{"openai", 1, "made-up-oa", "", 6},
	)
	cfg, err := deepSeekWebConfig(ctx, dbf)
	if err != nil || cfg == nil || cfg.apiKey != "made-up-a" || cfg.base != "https://proxy.example.invalid" {
		t.Fatalf("cfg = %+v, %v", cfg, err)
	}
	// A NULL enabled counts as enabled.
	cfg, err = deepSeekWebConfig(ctx, g268DB(t, "", []any{"deepseek", nil, "made-up-n", nil, 1}))
	if err != nil || cfg == nil || cfg.apiKey != "made-up-n" || cfg.base != "https://api.deepseek.com" {
		t.Fatalf("null enabled: %+v, %v", cfg, err)
	}
	if cfg, err := deepSeekWebConfig(ctx, g268DB(t, "", []any{"openai", 1, "made-up", "", 1})); cfg != nil || err != nil {
		t.Fatalf("none: %+v, %v", cfg, err)
	}
	if _, err := deepSeekWebConfig(ctx, g268DB(t, "", []any{"deepseek", 1, "made-up-é", "", 1})); !errors.Is(err, errNativeFallback) {
		t.Fatalf("non-ASCII key: %v", err)
	}
	// No providers table: none, as getAllProviders() failing is.
	if cfg, err := deepSeekWebConfig(ctx, g267DB(t, "")); cfg != nil || err != nil {
		t.Fatalf("no table: %+v, %v", cfg, err)
	}
	if !webEngineIsDeepSeek(ctx, dbf) || webEngineIsDeepSeek(ctx, g267DB(t, `{"webSearch":{"engine":"google"}}`)) {
		t.Fatal("engine check")
	}
}

func TestG268CallErrors(t *testing.T) {
	ctx := context.Background()
	cfg := &deepSeekCfg{apiKey: "made-up", base: "https://proxy.example.invalid"}
	long := strings.Repeat("x", 250)
	for _, c := range []struct {
		api, body, want string
		status          int
	}{
		{"Search", `{"error":{"message":"bad key"}}`, "DeepSeek Search API: the API key was rejected (401) (bad key). Check the DeepSeek provider's key in Settings → Providers.", 401},
		{"Fetch", `{"error":{"message":5}}`, "DeepSeek Fetch API: insufficient balance (402). Top up the DeepSeek account, or switch Settings → Web Search back to Google.", 402},
		{"Fetch", "  denied  ", "DeepSeek Fetch API: the request was refused by DeepSeek's security policy (403) (denied).", 403},
		{"Fetch", `{}`, "DeepSeek Fetch API: no usable content at this URL (404).", 404},
		{"Search", `nope`, "DeepSeek Search API: https://proxy.example.invalid has no Search API (404). It needs DeepSeek's official address or a proxy that forwards /v1/tools/search.", 404},
		{"Search", ``, "DeepSeek Search API timed out (504). Try again.", 504},
		{"Fetch", ``, "DeepSeek Fetch API: too many requests (429). Wait a moment and try again.", 429},
		{"Search", long, "DeepSeek Search API failed (500) (" + long[:200] + ").", 500},
		{"Search", `<html>`, "DeepSeek Search API answered with something that is not JSON (is https://proxy.example.invalid DeepSeek's address?).", 200},
	} {
		g268Fake(t, func(context.Context, string, *jsjson.Object) (*providers.FetchResult, error) {
			return g268Res(c.status, c.body), nil
		})
		_, err := deepSeekCall(ctx, nil, c.api, cfg, jsjson.Obj("query", "q"))
		var de *deepSeekWebError
		if !errors.As(err, &de) || de.msg != c.want {
			t.Errorf("%s %d: %v\nwant %s", c.api, c.status, err, c.want)
		}
	}
	// A lone surrogate escape is Node's to read.
	g268Fake(t, func(context.Context, string, *jsjson.Object) (*providers.FetchResult, error) {
		return g268Res(200, `{"content":"`+`\`+`ud800"}`), nil
	})
	if _, err := deepSeekCall(ctx, nil, "Fetch", cfg, jsjson.Obj("url", "u")); !errors.Is(err, errNativeFallback) {
		t.Errorf("surrogate: %v", err)
	}
	// An error that is not a fetch error is Node's too.
	g268Fake(t, func(context.Context, string, *jsjson.Object) (*providers.FetchResult, error) {
		return nil, errors.New("odd")
	})
	if _, err := deepSeekCall(ctx, nil, "Fetch", cfg, jsjson.Obj("url", "u")); !errors.Is(err, errNativeFallback) {
		t.Errorf("odd: %v", err)
	}
	// The call's own limit, and the turn's stop.
	old := deepSeekTimeouts
	deepSeekTimeouts = map[string]time.Duration{"Search": 30 * time.Millisecond, "Fetch": 30 * time.Millisecond}
	t.Cleanup(func() { deepSeekTimeouts = old })
	g268Fake(t, func(ctx context.Context, _ string, _ *jsjson.Object) (*providers.FetchResult, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	})
	_, err := deepSeekCall(ctx, nil, "Search", cfg, jsjson.Obj("query", "q"))
	var de *deepSeekWebError
	if !errors.As(err, &de) || !strings.HasPrefix(de.msg, "DeepSeek Search API timed out after ") {
		t.Errorf("timeout: %v", err)
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := deepSeekCall(cctx, nil, "Search", cfg, jsjson.Obj("query", "q")); !errors.Is(err, context.Canceled) {
		t.Errorf("stopped: %v", err)
	}
}

func TestG268Search(t *testing.T) {
	ctx := context.Background()
	cfg := &deepSeekCfg{apiKey: "made-up", base: "https://proxy.example.invalid"}
	now := func() time.Time { return time.Date(2026, 12, 11, 1, 2, 3, 0, time.UTC) }
	reqs := g268Fake(t, func(_ context.Context, url string, body *jsjson.Object) (*providers.FetchResult, error) {
		return g268Res(200, `{"results":[
			{"url":"https://a.example.invalid/1","title":"  ","snippet":"sa","summary":"Sum A"},
			{"url":"https://b.example.invalid/2","title":"B","snippet":"sb"},
			{"url":"  "},5,null,
			{"url":"https://a.example.invalid/1","title":"A2","snippet":"sa2","summary":"Sum A2"},
			{"url":"https://c.example.invalid/3","title":"C"}
		]}`), nil
	})
	out, err := searchWithDeepSeek(ctx, nil, cfg, "go "+strings.Repeat("é", 200), []string{"a.example.invalid", "a.example.invalid"}, nil, 3, false, now)
	if err != nil {
		t.Fatal(err)
	}
	r := (*reqs)[0]
	if r.url != "https://proxy.example.invalid/v1/tools/search" || r.auth != "Bearer made-up" {
		t.Fatalf("req %+v", r)
	}
	q := r.body.GetString("query")
	if !strings.HasPrefix(q, "site:a.example.invalid go ") || len([]rune(q)) != 128 {
		t.Fatalf("query %q (%d)", q, len([]rune(q)))
	}
	if c, _ := r.body.Get("count"); c != float64(10) {
		t.Fatalf("count %v", c)
	}
	if nc, _ := r.body.Get("need_content"); nc != false {
		t.Fatalf("need_content %v", nc)
	}
	// Only a.example.invalid is allowed; the filter keeps its first row,
	// which takes the last row's summary.
	got := string(jsjson.MustMarshal(out))
	want := `[{"title":"https://a.example.invalid/1","url":"https://a.example.invalid/1","snippet":"sa","summary":"Sum A2","fetchedAt":"2026-12-11T01:02:03.000Z"}]`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}

	// Two allowed domains: 50 asked; no site: prefix. A row without a
	// summary keeps its snippet as one; blocked rows drop.
	*reqs = nil
	out, err = searchWithDeepSeek(ctx, nil, cfg, "q", []string{"b.example.invalid", "c.example.invalid"}, []string{"c.example.invalid"}, 5, false, now)
	if err != nil {
		t.Fatal(err)
	}
	if c, _ := (*reqs)[0].body.Get("count"); c != float64(50) || (*reqs)[0].body.GetString("query") != "q" {
		t.Fatalf("req %v", (*reqs)[0].body)
	}
	got = string(jsjson.MustMarshal(out))
	if got != `[{"title":"B","url":"https://b.example.invalid/2","snippet":"sb","summary":"sb","fetchedAt":"2026-12-11T01:02:03.000Z"}]` {
		t.Fatalf("got %s", got)
	}

	// include_markdown: the page DeepSeek sent, with its summary.
	g268Fake(t, func(context.Context, string, *jsjson.Object) (*providers.FetchResult, error) {
		return g268Res(200, `{"results":[{"url":"https://d.example.invalid/","title":"D","summary":"Sum D","content":"# D\n\nThe quick fox reads the page about q and more words here to fill it up."}]}`), nil
	})
	out, err = searchWithDeepSeek(ctx, nil, cfg, "q", nil, nil, 2, true, now)
	if err != nil || len(out) != 1 {
		t.Fatalf("%v %v", out, err)
	}
	if out[0].GetString("summary") != "Sum D" || out[0].GetString("url") != "https://d.example.invalid/" {
		t.Fatalf("enriched %s", jsjson.MustMarshal(out[0]))
	}

	// A DeepSeek error is the tool's error.
	g268Fake(t, func(context.Context, string, *jsjson.Object) (*providers.FetchResult, error) {
		return g268Res(402, ``), nil
	})
	_, err = searchWithDeepSeek(ctx, nil, cfg, "q", nil, nil, 2, false, now)
	var te *nativeToolError
	if !errors.As(err, &te) || !strings.Contains(te.Msg, "insufficient balance (402)") {
		t.Fatalf("err %v", err)
	}
}

func TestG268Perform(t *testing.T) {
	ctx := context.Background()
	g268Fake(t, func(context.Context, string, *jsjson.Object) (*providers.FetchResult, error) {
		return g268Res(200, `{"results":[{"url":"https://a.example.invalid/","title":"A","summary":"S"}]}`), nil
	})
	ws := &webSearcher{engine: "deepseek", deepSeekDB: g268DB(t, g268Settings, []any{"deepseek", 1, "made-up", "", 1})}
	out, err := ws.perform(ctx, "q", nil, nil, 3, false)
	if err != nil || len(out) != 1 || out[0].GetString("summary") != "S" {
		t.Fatalf("%v %v", out, err)
	}
}

func TestG268Fetch(t *testing.T) {
	ctx := context.Background()
	rows := []any{"deepseek", 1, "made-up", "https://proxy.example.invalid/anthropic", 1}
	reqs := g268Fake(t, func(context.Context, string, *jsjson.Object) (*providers.FetchResult, error) {
		return g268Res(200, `{"title":"Page","content":"Body text of the page, long enough to need no warning at all here."}`), nil
	})
	tr := g267Turn(t, "", nil)
	tr.r.DB = g268DB(t, g268Settings, rows)
	out, ok, dsErr, err := tr.fetchViaDeepSeek(ctx, "https://a.example.invalid/x", "")
	if err != nil || !ok || dsErr != "" {
		t.Fatalf("%v %v %q %v", out, ok, dsErr, err)
	}
	o := out.(*jsjson.Object)
	if o.GetString("markdown") != "# Page\n\nBody text of the page, long enough to need no warning at all here." || o.GetString("contentType") != "text/markdown" {
		t.Fatalf("out %s", jsjson.MustMarshal(o))
	}
	if r := (*reqs)[0]; r.url != "https://proxy.example.invalid/v1/tools/fetch" || r.body.GetString("url") != "https://a.example.invalid/x" {
		t.Fatalf("req %+v", r)
	}

	// A page that starts with a heading keeps it.
	g268Fake(t, func(context.Context, string, *jsjson.Object) (*providers.FetchResult, error) {
		return g268Res(200, `{"title":"Page","content":"  # Own\n\nBody text of the page, long enough to need no warning at all."}`), nil
	})
	out, _, _, _ = tr.fetchViaDeepSeek(ctx, "https://a.example.invalid/x", "")
	if md := out.(*jsjson.Object).GetString("markdown"); !strings.HasPrefix(md, "  # Own") {
		t.Fatalf("md %q", md)
	}

	// Blank content: fetched directly, with the reason.
	g268Fake(t, func(context.Context, string, *jsjson.Object) (*providers.FetchResult, error) {
		return g268Res(200, `{"title":"Page","content":"  "}`), nil
	})
	_, ok, dsErr, err = tr.fetchViaDeepSeek(ctx, "https://a.example.invalid/x", "")
	if ok || err != nil || dsErr != "DeepSeek Fetch API returned no content for this URL." {
		t.Fatalf("%v %q %v", ok, dsErr, err)
	}
	_, err = deepSeekThenDirect(dsErr, nil, &nativeToolError{Msg: "Failed to fetch x: 500 "})
	if err == nil || err.Error() != "DeepSeek Fetch API returned no content for this URL. Fetching it directly failed too: Failed to fetch x: 500 " {
		t.Fatalf("combined %v", err)
	}
	if _, err := deepSeekThenDirect("", nil, &nativeToolError{Msg: "m"}); err.Error() != "m" {
		t.Fatalf("plain %v", err)
	}
	if _, err := deepSeekThenDirect(dsErr, nil, errNativeFallback); !errors.Is(err, errNativeFallback) {
		t.Fatalf("fallback %v", err)
	}

	// Not asked: other engines, non-http URLs, signed-in sites, no provider.
	g268Fake(t, func(context.Context, string, *jsjson.Object) (*providers.FetchResult, error) {
		t.Error("asked DeepSeek")
		return nil, errors.New("asked")
	})
	for name, setup := range map[string]func(*turn) string{
		"google": func(x *turn) string {
			x.r.DB = g268DB(t, `{"webSearch":{"engine":"google"}}`, rows)
			return "https://a.example.invalid/"
		},
		"file": func(x *turn) string { return "file:///etc/hosts" },
		"cookie": func(x *turn) string {
			x.r.ToolCookies = func(_, _, _ string) (string, error) { return "sid=1", nil }
			return "https://a.example.invalid/"
		},
		"nokey": func(x *turn) string {
			x.r.DB = g268DB(t, g268Settings)
			return "https://a.example.invalid/"
		},
	} {
		x := g267Turn(t, "", nil)
		x.r.DB = g268DB(t, g268Settings, rows)
		u := setup(x)
		_, ok, dsErr, err := x.fetchViaDeepSeek(ctx, u, "")
		if ok || dsErr != "" || err != nil {
			t.Errorf("%s: %v %q %v", name, ok, dsErr, err)
		}
	}

	// The turn stopped while DeepSeek fetched: the stop, not a direct fetch.
	cctx, cancel := context.WithCancel(ctx)
	g268Fake(t, func(ctx context.Context, _ string, _ *jsjson.Object) (*providers.FetchResult, error) {
		cancel()
		return nil, ctx.Err()
	})
	if _, _, _, err := tr.fetchViaDeepSeek(cctx, "https://a.example.invalid/x", ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("stopped: %v", err)
	}
}

func TestG268Dispatch(t *testing.T) {
	tr := g267Turn(t, "", nil)
	if tr.webViaNode(&nodebridge.TurnNativeWeb{Engine: "deepseek"}) {
		t.Fatal("deepseek runs in Go")
	}
	t.Setenv("ALMA_NODE_WEB_DEEPSEEK", "1")
	if !tr.webViaNode(&nodebridge.TurnNativeWeb{Engine: "deepseek"}) {
		t.Fatal("kill switch")
	}
}
