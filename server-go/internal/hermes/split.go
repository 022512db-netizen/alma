package hermes

import (
	"iter"
	"strings"

	"github.com/yetone/alma/server-go/ai/provider"
)

// A thinking model on the hermes path (DeepSeek through a routing group with
// no catalog entry) sometimes opens its <tool_call> while still reasoning and
// closes it in the answer: the reasoning ends in `<tool_call>{"name":"Bash",…`
// and the text starts with the rest and `</tool_call>`. The parser only reads
// text, so the call never ran and the reply showed a bare `</tool_call>` after
// the thinking (Discord: WuSix).
//
// stitchSplitToolCalls sits under the parser and moves such a call back into
// the text: reasoning is held from an unclosed <tool_call>; a call closed
// inside the reasoning is released there untouched, and a held one is handed
// to the text only once the text closes it. Anything else (a finish, another
// part, too much text without a close) releases the hold as the reasoning it
// was. Mirrors electron/hermes-split-tool-calls.ts.

const maxSplitToolCallHold = 64 << 10

type splitStitch struct {
	out []provider.StreamPart

	rID  string
	rBuf string // held reasoning: an unclosed <tool_call>…, or a partial "<tool_c"

	pending  bool                  // reasoning ended (or text began) inside an open call
	rEnd     *provider.StreamPart  // the held reasoning-end
	held     []provider.StreamPart // text-start / text-end held with the answer
	tID      string
	tBuf     string
	tStarted bool
}

func (s *splitStitch) emit(p provider.StreamPart) { s.out = append(s.out, p) }

// splitReasoningHold returns how much of buf can go out as reasoning now; the
// rest is an open call (or a partial open tag) to hold.
func splitReasoningHold(buf string) int {
	done := 0
	for {
		i := strings.Index(buf[done:], toolCallStart)
		if i < 0 {
			break
		}
		open := done + i
		j := strings.Index(buf[open+len(toolCallStart):], toolCallEnd)
		if j < 0 {
			if len(buf)-open > maxSplitToolCallHold {
				return len(buf)
			}
			return open
		}
		done = open + len(toolCallStart) + j + len(toolCallEnd)
	}
	if p := getPotentialStartIndex(buf[done:], toolCallStart); p >= 0 {
		return done + p
	}
	return len(buf)
}

func (s *splitStitch) reasoningDelta(p provider.StreamPart) {
	s.rID = p.ID
	s.rBuf += p.Delta
	n := splitReasoningHold(s.rBuf)
	if n > 0 {
		q := p
		q.Delta = s.rBuf[:n]
		s.emit(q)
		s.rBuf = s.rBuf[n:]
	}
}

func (s *splitStitch) openCallHeld() bool { return strings.HasPrefix(s.rBuf, toolCallStart) }

func (s *splitStitch) flushReasoning() {
	if s.rBuf != "" {
		s.emit(provider.StreamPart{Type: provider.StreamReasoningDelta, ID: s.rID, Delta: s.rBuf})
		s.rBuf = ""
	}
}

// release gives the held reasoning back as reasoning, then the held answer.
func (s *splitStitch) release() {
	s.flushReasoning()
	if s.rEnd != nil {
		s.emit(*s.rEnd)
	}
	s.replayText("")
}

// commit hands the held call to the text: the reasoning ends where the call
// began, and the answer starts with it.
func (s *splitStitch) commit() {
	call := s.rBuf
	s.rBuf = ""
	if s.rEnd != nil {
		s.emit(*s.rEnd)
	}
	s.replayText(call)
}

func (s *splitStitch) replayText(prefix string) {
	wrote := false
	for _, h := range s.held {
		if h.Type == provider.StreamTextEnd && !wrote {
			s.writeText(prefix)
			wrote = true
		}
		s.emit(h)
		if h.Type == provider.StreamTextStart && !wrote {
			s.writeText(prefix)
			wrote = true
		}
	}
	if !wrote {
		s.writeText(prefix)
	}
	s.pending, s.rEnd, s.held, s.tBuf, s.tStarted = false, nil, nil, "", false
}

func (s *splitStitch) writeText(prefix string) {
	if d := prefix + s.tBuf; d != "" {
		id := s.tID
		if id == "" {
			id = "txt-0"
		}
		s.emit(provider.StreamPart{Type: provider.StreamTextDelta, ID: id, Delta: d})
	}
}

func (s *splitStitch) push(p provider.StreamPart) []provider.StreamPart {
	s.out = s.out[:0]
	s.handle(p)
	return s.out
}

func (s *splitStitch) handle(p provider.StreamPart) {
	if s.pending {
		switch p.Type {
		case provider.StreamTextStart, provider.StreamTextEnd:
			if p.Type == provider.StreamTextStart {
				s.tID = p.ID
			}
			s.held = append(s.held, p)
			return
		case provider.StreamTextDelta:
			if s.tID == "" {
				s.tID = p.ID
			}
			s.tBuf += p.Delta
			if strings.Contains(s.tBuf, toolCallEnd) {
				s.commit()
			} else if len(s.tBuf) > maxSplitToolCallHold {
				s.release()
			}
			return
		default:
			s.release()
		}
	}
	s.handleFree(p)
}

func (s *splitStitch) handleFree(p provider.StreamPart) {
	switch p.Type {
	case provider.StreamReasoningDelta:
		s.reasoningDelta(p)
	case provider.StreamReasoningEnd:
		if s.openCallHeld() {
			end := p
			s.rEnd = &end
			s.pending = true
			s.tID, s.tBuf, s.held = "", "", nil
			return
		}
		s.flushReasoning()
		s.emit(p)
	case provider.StreamTextStart, provider.StreamTextDelta:
		if s.openCallHeld() {
			// Text began without a reasoning-end: hold as if it had ended.
			s.pending = true
			s.tID, s.tBuf, s.held = "", "", nil
			s.handle(p)
			return
		}
		s.flushReasoning()
		s.emit(p)
	default:
		s.flushReasoning()
		s.emit(p)
	}
}

func (s *splitStitch) end() []provider.StreamPart {
	s.out = s.out[:0]
	if s.pending {
		s.release()
	} else {
		s.flushReasoning()
	}
	return s.out
}

func stitchSplitToolCalls(src iter.Seq[provider.StreamPart]) iter.Seq[provider.StreamPart] {
	return func(yield func(provider.StreamPart) bool) {
		s := &splitStitch{}
		for p := range src {
			for _, q := range s.push(p) {
				if !yield(q) {
					return
				}
			}
		}
		for _, q := range s.end() {
			if !yield(q) {
				return
			}
		}
	}
}
