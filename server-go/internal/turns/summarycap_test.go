package turns

import (
	"context"
	"errors"
	"iter"
	"regexp"
	"testing"

	"github.com/yetone/alma/server-go/ai/provider"
)

// summaryCapModel records each call's maxOutputTokens.
type summaryCapModel struct{ seen []*int }

func (m *summaryCapModel) Provider() string { return "test" }
func (m *summaryCapModel) ModelID() string  { return "m" }
func (m *summaryCapModel) SupportedURLs(context.Context) map[string][]*regexp.Regexp {
	return nil
}
func (m *summaryCapModel) DoGenerate(context.Context, provider.CallOptions) (*provider.GenerateResult, error) {
	return nil, errors.New("stream only")
}
func (m *summaryCapModel) DoStream(_ context.Context, o provider.CallOptions) (*provider.StreamResult, error) {
	m.seen = append(m.seen, o.MaxOutputTokens)
	seq := iter.Seq[provider.StreamPart](func(yield func(provider.StreamPart) bool) {
		for _, p := range []provider.StreamPart{{Type: "stream-start"}, {Type: "text-start", ID: "1"}, {Type: "text-delta", ID: "1", Delta: "ok"},
			{Type: "text-end", ID: "1"}, {Type: "finish", FinishReason: &provider.FinishReason{Unified: "stop"}}} {
			if !yield(p) {
				return
			}
		}
	})
	return &provider.StreamResult{Stream: seq}, nil
}

// The summary call sends maxOutputTokens: the cap, or the model's own limit
// when lower; none when the limit is unknown (Discord: Wakkana).
func TestSummaryOutputCap(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	for _, c := range []struct {
		limit *float64
		want  int
	}{{f(4096), 4096}, {f(128000), summaryOutputCap}, {nil, 0}, {f(0), 0}} {
		m := &summaryCapModel{}
		text, _, err := streamSummary(withSummaryOutputCap(context.Background(), c.limit), m, "sys", "x")
		if err != nil || text != "ok" || len(m.seen) != 1 {
			t.Fatal(text, err, len(m.seen))
		}
		got := 0
		if m.seen[0] != nil {
			got = *m.seen[0]
		}
		if got != c.want {
			t.Fatalf("limit %v: sent %d, want %d", c.limit, got, c.want)
		}
	}
}
