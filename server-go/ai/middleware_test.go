package ai

import (
	"context"
	"iter"
	"regexp"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/provider"
)

type fakeModel struct{ log *[]string }

func (f fakeModel) Provider() string                                         { return "fake.chat" }
func (f fakeModel) ModelID() string                                          { return "m1" }
func (f fakeModel) SupportedURLs(context.Context) map[string][]*regexp.Regexp { return nil }
func (f fakeModel) DoGenerate(_ context.Context, o provider.CallOptions) (*provider.GenerateResult, error) {
	*f.log = append(*f.log, "generate "+o.StopSequences[0])
	return &provider.GenerateResult{Content: []provider.Content{{Type: "text", Text: "hi"}},
		FinishReason: provider.FinishReason{Unified: "stop"}}, nil
}
func (f fakeModel) DoStream(_ context.Context, o provider.CallOptions) (*provider.StreamResult, error) {
	*f.log = append(*f.log, "stream "+o.StopSequences[0])
	seq := iter.Seq[provider.StreamPart](func(yield func(provider.StreamPart) bool) {
		in := 3
		for _, p := range []provider.StreamPart{{Type: "text-start", ID: "1"}, {Type: "text-delta", ID: "1", Delta: "yo"},
			{Type: "text-end", ID: "1"}, {Type: "finish", FinishReason: &provider.FinishReason{Unified: "stop"},
				Usage: &provider.Usage{InputTokens: provider.InputTokens{Total: &in}}}} {
			if !yield(p) {
				return
			}
		}
	})
	return &provider.StreamResult{Stream: seq}, nil
}

func TestWrapLanguageModel(t *testing.T) {
	var log []string
	tag := func(name string) LanguageModelMiddleware {
		return LanguageModelMiddleware{
			TransformParams: func(_ context.Context, typ MiddlewareCallType, p provider.CallOptions, _ provider.LanguageModel) (provider.CallOptions, error) {
				log = append(log, name+" transform "+string(typ))
				if len(p.StopSequences) == 0 {
					p.StopSequences = []string{""}
				}
				p.StopSequences = []string{p.StopSequences[0] + name}
				return p, nil
			},
			WrapStream: func(_ context.Context, w WrapCall) (*provider.StreamResult, error) {
				log = append(log, name+" wrapStream")
				res, err := w.DoStream()
				if err != nil {
					return nil, err
				}
				inner := res.Stream
				res.Stream = func(yield func(provider.StreamPart) bool) {
					for p := range inner {
						if p.Type == "finish" {
							log = append(log, name+" saw finish")
						}
						if !yield(p) {
							return
						}
					}
				}
				return res, nil
			},
		}
	}
	m := WrapLanguageModel(WrapLanguageModelOptions{Model: fakeModel{&log}, Middleware: []LanguageModelMiddleware{tag("A"), tag("B")}, ModelID: "override"})
	if m.ModelID() != "override" || m.Provider() != "fake.chat" {
		t.Fatalf("ids %s %s", m.Provider(), m.ModelID())
	}
	p := "x"
	r := StreamText(context.Background(), StreamTextOptions{Model: m, PromptOptions: PromptOptions{Prompt: &p}})
	text, err := r.Text()
	if err != nil || text != "yo" {
		t.Fatalf("text %q %v", text, err)
	}
	got := strings.Join(log, "|")
	want := "A transform stream|A wrapStream|B transform stream|B wrapStream|stream AB|B saw finish|A saw finish"
	if got != want {
		t.Fatalf("log\n got %s\nwant %s", got, want)
	}
	log = nil
	g, err := GenerateText(context.Background(), GenerateTextOptions{Model: m, PromptOptions: PromptOptions{Prompt: &p}})
	if err != nil || g.Text() != "hi" {
		t.Fatalf("generate %v", err)
	}
	if got := strings.Join(log, "|"); got != "A transform generate|B transform generate|generate AB" {
		t.Fatalf("generate log %s", got)
	}
}
