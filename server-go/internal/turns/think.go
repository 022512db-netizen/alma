package turns

// <think>…</think> and <thinking>…</thinking> an upstream leaves in the
// reply's text become a reasoning part (Discord: xiaoyumuxi): some
// OpenAI-compatible gateways put the model's reasoning summary into the
// content wrapped in such a tag, and the chat showed the tags and the summary
// as part of the answer. Only a tag that opens a line is taken, so prose or
// code that merely mentions one stays as written. The Go half of
// electron/think-tags.ts.

import (
	"context"
	"iter"
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/provider"
)

var thinkOpeners = [][2]string{
	{"<thinking>", "</thinking>"},
	{"<think>", "</think>"},
}

type thinkPiece struct {
	kind string // "text", "reasoning", "open", "close"
	text string
}

// thinkSplitter splits one text part's deltas into text and reasoning.
type thinkSplitter struct {
	buf       string
	close     string
	inside    bool
	lineStart bool
}

func newThinkSplitter() *thinkSplitter { return &thinkSplitter{lineStart: true} }

func (s *thinkSplitter) push(delta string) []thinkPiece {
	s.buf += delta
	var out []thinkPiece
	emit := func(kind, t string) {
		if t == "" {
			return
		}
		out = append(out, thinkPiece{kind: kind, text: t})
		if kind == "text" {
			s.lineStart = strings.HasSuffix(t, "\n")
		}
	}
	for {
		if !s.inside {
			held, opened := false, false
			for i := 0; i <= len(s.buf); {
				if i > 0 || s.lineStart {
					rest := s.buf[i:]
					if rest == "" {
						break
					}
					var full *[2]string
					partial := false
					for k := range thinkOpeners {
						o := thinkOpeners[k][0]
						if strings.HasPrefix(rest, o) {
							full = &thinkOpeners[k]
							break
						}
						if strings.HasPrefix(o, rest) {
							partial = true
						}
					}
					if full != nil {
						emit("text", s.buf[:i])
						out = append(out, thinkPiece{kind: "open"})
						s.inside, s.close = true, full[1]
						s.buf = rest[len(full[0]):]
						opened = true
						break
					}
					if partial {
						emit("text", s.buf[:i])
						s.buf = rest
						held = true
						break
					}
				}
				j := strings.IndexByte(s.buf[i:], '\n')
				if j < 0 {
					break
				}
				i += j + 1
			}
			if opened {
				continue
			}
			if !held {
				emit("text", s.buf)
				s.buf = ""
			}
			return out
		}
		if j := strings.Index(s.buf, s.close); j >= 0 {
			emit("reasoning", s.buf[:j])
			out = append(out, thinkPiece{kind: "close"})
			s.buf = strings.TrimLeft(s.buf[j+len(s.close):], "\n")
			s.inside, s.close = false, ""
			s.lineStart = true
			continue
		}
		keep := 0
		for k := min(len(s.close)-1, len(s.buf)); k > 0; k-- {
			if strings.HasPrefix(s.close, s.buf[len(s.buf)-k:]) {
				keep = k
				break
			}
		}
		emit("reasoning", s.buf[:len(s.buf)-keep])
		s.buf = s.buf[len(s.buf)-keep:]
		return out
	}
}

// flush gives what is held at the end: an unclosed tag's reasoning ends there.
func (s *thinkSplitter) flush() []thinkPiece {
	var out []thinkPiece
	if s.inside {
		if s.buf != "" {
			out = append(out, thinkPiece{kind: "reasoning", text: s.buf})
		}
		out = append(out, thinkPiece{kind: "close"})
	} else if s.buf != "" {
		out = append(out, thinkPiece{kind: "text", text: s.buf})
	}
	s.buf, s.inside, s.close = "", false, ""
	return out
}

// splitThinkText is thinkSplitter over a whole text, for doGenerate.
func splitThinkText(text string) []thinkPiece {
	s := newThinkSplitter()
	pieces := append(s.push(text), s.flush()...)
	var out []thinkPiece
	for _, p := range pieces {
		switch p.kind {
		case "open":
			out = append(out, thinkPiece{kind: "reasoning"})
		case "close":
			out = append(out, thinkPiece{kind: "text"})
		default:
			if n := len(out); n > 0 && out[n-1].kind == p.kind {
				out[n-1].text += p.text
			} else {
				out = append(out, p)
			}
		}
	}
	kept := out[:0]
	for _, p := range out {
		if p.text != "" {
			kept = append(kept, p)
		}
	}
	return kept
}

func mayOpenThink(s string) bool { return strings.Contains(s, "<think") }

// thinkGenerate takes the tags out of a generate result's text parts.
func thinkGenerate(res *provider.GenerateResult) *provider.GenerateResult {
	hit := false
	for _, c := range res.Content {
		if c.Type == provider.PartText && mayOpenThink(c.Text) {
			hit = true
			break
		}
	}
	if !hit {
		return res
	}
	out := *res
	out.Content = nil
	for _, c := range res.Content {
		if c.Type != provider.PartText || !mayOpenThink(c.Text) {
			out.Content = append(out.Content, c)
			continue
		}
		for _, p := range splitThinkText(c.Text) {
			if p.kind == "text" {
				t := c
				t.Text = p.text
				out.Content = append(out.Content, t)
			} else {
				out.Content = append(out.Content, provider.Content{Type: provider.PartReasoning, Text: p.text})
			}
		}
	}
	return &out
}

type thinkOpen struct {
	split       *thinkSplitter
	start       provider.StreamPart
	textID      string
	n           int
	reasoningID string
}

// thinkStream takes the tags out of a stream's text parts, the text before
// and after a tag in parts of their own around the reasoning.
func thinkStream(src iter.Seq[provider.StreamPart]) iter.Seq[provider.StreamPart] {
	return func(yield func(provider.StreamPart) bool) {
		open := map[string]*thinkOpen{}
		var order []string
		emit := func(o *thinkOpen, pieces []thinkPiece) bool {
			for _, p := range pieces {
				switch p.kind {
				case "open":
					if o.textID != "" && !yield(provider.StreamPart{Type: provider.StreamTextEnd, ID: o.textID}) {
						return false
					}
					o.textID = ""
					o.reasoningID = o.start.ID + "-think-" + strconv.Itoa(o.n)
					o.n++
					if !yield(provider.StreamPart{Type: provider.StreamReasoningStart, ID: o.reasoningID}) {
						return false
					}
				case "close":
					if o.reasoningID != "" && !yield(provider.StreamPart{Type: provider.StreamReasoningEnd, ID: o.reasoningID}) {
						return false
					}
					o.reasoningID = ""
				case "reasoning":
					if o.reasoningID != "" && !yield(provider.StreamPart{Type: provider.StreamReasoningDelta, ID: o.reasoningID, Delta: p.text}) {
						return false
					}
				default:
					if o.textID == "" {
						o.textID = o.start.ID
						if o.n > 0 {
							o.textID = o.start.ID + "-t" + strconv.Itoa(o.n)
						}
						st := o.start
						st.ID = o.textID
						if !yield(st) {
							return false
						}
					}
					if !yield(provider.StreamPart{Type: provider.StreamTextDelta, ID: o.textID, Delta: p.text}) {
						return false
					}
				}
			}
			return true
		}
		for part := range src {
			switch part.Type {
			case provider.StreamTextStart:
				if _, had := open[part.ID]; !had {
					order = append(order, part.ID)
				}
				open[part.ID] = &thinkOpen{split: newThinkSplitter(), start: part}
				continue
			case provider.StreamTextDelta:
				if o := open[part.ID]; o != nil {
					if !emit(o, o.split.push(part.Delta)) {
						return
					}
					continue
				}
			case provider.StreamTextEnd:
				if o := open[part.ID]; o != nil {
					delete(open, part.ID)
					if !emit(o, o.split.flush()) {
						return
					}
					// A text part that was all reasoning still opens and
					// closes, as the upstream sent one.
					if o.textID == "" && o.n == 0 && !yield(o.start) {
						return
					}
					if o.textID != "" || o.n == 0 {
						end := part
						end.ID = o.start.ID
						if o.textID != "" {
							end.ID = o.textID
						}
						if !yield(end) {
							return
						}
					}
					continue
				}
			}
			if !yield(part) {
				return
			}
		}
		for _, id := range order {
			o := open[id]
			if o == nil {
				continue
			}
			if !emit(o, o.split.flush()) {
				return
			}
			if o.textID != "" && !yield(provider.StreamPart{Type: provider.StreamTextEnd, ID: o.textID}) {
				return
			}
		}
	}
}

// withThinkTags wraps m so a <think>/<thinking> in its text is reasoning.
func withThinkTags(m provider.LanguageModel) provider.LanguageModel {
	return ai.WrapLanguageModel(ai.WrapLanguageModelOptions{Model: m, Middleware: []ai.LanguageModelMiddleware{{
		WrapGenerate: func(_ context.Context, w ai.WrapCall) (*provider.GenerateResult, error) {
			res, err := w.DoGenerate()
			if err != nil || res == nil {
				return res, err
			}
			return thinkGenerate(res), nil
		},
		WrapStream: func(_ context.Context, w ai.WrapCall) (*provider.StreamResult, error) {
			res, err := w.DoStream()
			if err != nil || res == nil {
				return res, err
			}
			out := *res
			out.Stream = thinkStream(res.Stream)
			return &out, nil
		},
	}}})
}
