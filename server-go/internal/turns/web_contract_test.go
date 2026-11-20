package turns

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/internal/providers"
)

// TestWebContract replays testdata/web_contract.json (written by
// electron/tools/webContract.test.ts from Node's tools) against Go's
// headless WebSearch and WebFetch, with the network stubbed by the same
// canned responses.
type webContractRoute struct {
	Status      int     `json:"status"`
	StatusText  string  `json:"statusText"`
	ContentType *string `json:"contentType"`
	Body        string  `json:"body"`
	FinalURL    string  `json:"finalUrl"`
}

type webContractCase struct {
	Name     string                      `json:"name"`
	Tool     string                      `json:"tool"`
	Input    json.RawMessage             `json:"input"`
	Messages []webContractMessage        `json:"messages"`
	Routes   map[string]webContractRoute `json:"routes"`
	Expected struct {
		Output *string `json:"output"`
		Error  *string `json:"error"`
	} `json:"expected"`
}

type webContractMessage struct {
	Role    string `json:"role"`
	Content []struct {
		Type     string          `json:"type"`
		ToolName string          `json:"toolName"`
		Output   json.RawMessage `json:"output"`
	} `json:"content"`
}

var contractTimeRe = regexp.MustCompile(`"(fetchedAt|retrievedAt)":"[^"]*"`)

func (c *webContractCase) get(t *testing.T) func(ctx context.Context, rawURL string, headers []providers.Header) (*providers.FetchResult, error) {
	return func(ctx context.Context, rawURL string, headers []providers.Header) (*providers.FetchResult, error) {
		r, ok := c.Routes[rawURL]
		if !ok {
			t.Errorf("unexpected fetch %s", rawURL)
			return nil, errors.New("unexpected fetch")
		}
		h := http.Header{}
		if r.ContentType != nil {
			h.Set("Content-Type", *r.ContentType)
		}
		return &providers.FetchResult{Status: r.Status, StatusText: r.StatusText, Header: h, Body: []byte(r.Body), FinalURL: r.FinalURL}, nil
	}
}

func (c *webContractCase) messages(t *testing.T) []ai.ModelMessage {
	var out []ai.ModelMessage
	for _, m := range c.Messages {
		mm := ai.ModelMessage{Role: m.Role, Parts: []ai.ModelPart{}}
		for _, p := range m.Content {
			part := ai.ModelPart{Type: p.Type, ToolName: p.ToolName}
			if len(p.Output) > 0 {
				var o struct {
					Type  string          `json:"type"`
					Value json.RawMessage `json:"value"`
				}
				if err := json.Unmarshal(p.Output, &o); err != nil {
					t.Fatal(err)
				}
				v, err := jsjson.Decode(o.Value)
				if err != nil {
					t.Fatal(err)
				}
				part.Output = &provider.ToolResultOutput{Type: o.Type, Value: v}
			}
			mm.Parts = append(mm.Parts, part)
		}
		out = append(out, mm)
	}
	return out
}

func TestWebContract(t *testing.T) {
	raw, err := os.ReadFile("testdata/web_contract.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []webContractCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			v, err := jsjson.Decode(c.Input)
			if err != nil {
				t.Fatal(err)
			}
			in := v.(*jsjson.Object)
			var out any
			switch c.Tool {
			case "WebSearch":
				ws := &webSearcher{get: c.get(t), userAgent: "UA"}
				out, err = ws.run(context.Background(), in, c.messages(t), "", now)
			case "WebFetch":
				out, err = webFetchRun(context.Background(), c.get(t), in)
			}
			if errors.Is(err, errNativeFallback) {
				t.Fatalf("fell back to Node")
			}
			if c.Expected.Error != nil {
				var te *nativeToolError
				if !errors.As(err, &te) || te.Msg != *c.Expected.Error {
					t.Fatalf("error = %v, want %q", err, *c.Expected.Error)
				}
				return
			}
			if err != nil {
				t.Fatalf("error = %v", err)
			}
			got := contractTimeRe.ReplaceAllString(jsjson.MarshalString(out), `"$1":"<t>"`)
			if c.Expected.Output == nil || got != *c.Expected.Output {
				t.Fatalf("output mismatch\n got: %s\nwant: %v", got, deref(c.Expected.Output))
			}
		})
	}
}

func deref(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}

// TestWebSearchTimeouts: a request past its own timeout fails that page with
// AbortSignal.timeout's message; a SERP still pending at the hard timeout
// fails the search as Node's does.
func TestWebSearchTimeouts(t *testing.T) {
	hard, visit := webSearchHardTimeout, webSearchVisitTimeout
	defer func() { webSearchHardTimeout, webSearchVisitTimeout = hard, visit }()
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	serp := `<html><body><div class="result"><a class="result__a" href="https://slow.example/">Slow</a><a class="result__snippet">s</a></div></body></html>`
	block := func(ctx context.Context) (*providers.FetchResult, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}

	webSearchHardTimeout, webSearchVisitTimeout = 2*time.Second, 50*time.Millisecond
	ws := &webSearcher{get: func(ctx context.Context, u string, _ []providers.Header) (*providers.FetchResult, error) {
		if u == "https://slow.example/" {
			return block(ctx)
		}
		return &providers.FetchResult{Status: 200, StatusText: "OK", Header: http.Header{"Content-Type": {"text/html"}}, Body: []byte(serp)}, nil
	}}
	out, err := ws.run(context.Background(), jsjson.Obj("query", "slow"), nil, "", now)
	if err != nil {
		t.Fatal(err)
	}
	got := jsjson.MarshalString(out)
	want := `{"query":"slow","results":[{"title":"Slow","url":"https://slow.example/","snippet":"s","error":"The operation was aborted due to timeout","citationIndex":1}]}`
	if got != want {
		t.Fatalf("got %s\nwant %s", got, want)
	}

	webSearchHardTimeout, webSearchVisitTimeout = 50*time.Millisecond, 2*time.Second
	ws = &webSearcher{get: func(ctx context.Context, u string, _ []providers.Header) (*providers.FetchResult, error) {
		return block(ctx)
	}}
	_, err = ws.run(context.Background(), jsjson.Obj("query", "slow"), nil, "", now)
	var te *nativeToolError
	if !errors.As(err, &te) || te.Msg != "Search timed out after 90s." {
		t.Fatalf("err = %v", err)
	}

}

func TestReserveCitationBlock(t *testing.T) {
	if got := reserveCitationBlock("", 3, 2); got != 4 {
		t.Fatalf("no key: %d", got)
	}
	// A key of its own: the blocks outlive the test (-count=N reruns it).
	key := fmt.Sprintf("turn-x-%d", time.Now().UnixNano())
	if a, b := reserveCitationBlock(key, 3, 2), reserveCitationBlock(key, 3, 4); a != 4 || b != 6 {
		t.Fatalf("same turn: %d %d", a, b)
	}
}

// TestSerpLooksRelevant mirrors webSearch.test.ts's serpLooksRelevant cases.
func TestSerpLooksRelevant(t *testing.T) {
	const query = "S16 全球总决赛 冠军 战队"
	titles := func(ts ...string) []serpResult {
		var out []serpResult
		for i, title := range ts {
			out = append(out, serpResult{title: title, url: "https://example.com/" + string(rune('a'+i))})
		}
		return out
	}
	for _, c := range []struct {
		query   string
		results []serpResult
		want    bool
	}{
		{query, titles("World of Solitaire", "哔哩哔哩 - bilibili", "即梦AI - 一站式AI创作平台", "Asia-Pacific Economic Cooperation"), false},
		{query, titles("2026英雄联盟全球总决赛_百度百科", "BLG夺得S16全球总决赛冠军", "英雄联盟S16赛程", "Some unrelated page"), true},
		{"who won worlds 2026", titles("BLG wins Worlds 2026"), true},
		{"the of", titles("anything"), true},
	} {
		got, ok := serpLooksRelevant(c.query, c.results)
		if !ok || got != c.want {
			t.Errorf("serpLooksRelevant(%q) = %v, %v; want %v", c.query, got, ok, c.want)
		}
	}
	if _, ok := serpLooksRelevant("ΣΟΦΙΑ", titles("x")); ok {
		t.Errorf("a capital sigma should fall back to Node")
	}
}
