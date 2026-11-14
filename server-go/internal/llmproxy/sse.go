package llmproxy

// sse.go: the OpenAI SDK's SSE reading (core/streaming.ts iterSSEChunks /
// SSEDecoder, internal/decoders/line.ts LineDecoder), ported literally,
// quirks included, and a streaming TextDecoder.

import (
	"io"
	"strings"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// decodeText is `new TextDecoder().decode(b)`: replacement characters for
// ill-formed input, a leading BOM dropped.
func decodeText(b []byte) string {
	return strings.TrimPrefix(jsonx.DecodeUTF8(b), "\uFEFF")
}

// textStream is one TextDecoder fed with `{ stream: true }`.
type textStream struct {
	pending []byte
	started bool
}

func (t *textStream) decode(b []byte, stream bool) string {
	buf := append(t.pending, b...)
	t.pending = nil
	cut := len(buf)
	if stream {
		// Hold back an incomplete sequence at the end.
		for i := len(buf) - 1; i >= 0 && i >= len(buf)-3; i-- {
			if utf8.RuneStart(buf[i]) {
				if !utf8.FullRune(buf[i:]) {
					cut = i
				}
				break
			}
		}
		t.pending = append([]byte(nil), buf[cut:]...)
	}
	s := jsonx.DecodeUTF8(buf[:cut])
	if !t.started && (s != "" || !stream) {
		t.started = true
		s = strings.TrimPrefix(s, "\uFEFF")
	}
	return s
}

// lineDecoder is the SDK's LineDecoder.
type lineDecoder struct {
	buf []byte
	cr  int // -1: null
}

func newLineDecoder() *lineDecoder { return &lineDecoder{cr: -1} }

func findNewline(b []byte, start int) (preceding, index int, carriage, ok bool) {
	if start < 0 {
		start = 0
	}
	for i := start; i < len(b); i++ {
		if b[i] == '\n' {
			return i, i + 1, false, true
		}
		if b[i] == '\r' {
			return i, i + 1, true, true
		}
	}
	return 0, 0, false, false
}

func (d *lineDecoder) decode(chunk []byte) []string {
	d.buf = append(d.buf, chunk...)
	var lines []string
	for {
		preceding, index, carriage, ok := findNewline(d.buf, d.cr)
		if !ok {
			break
		}
		if carriage && d.cr < 0 {
			d.cr = index
			continue
		}
		if d.cr >= 0 && (index != d.cr+1 || carriage) {
			end := d.cr - 1
			lines = append(lines, decodeText(d.buf[:end]))
			d.buf = d.buf[d.cr:]
			d.cr = -1
			continue
		}
		end := preceding
		if d.cr >= 0 {
			end = preceding - 1
		}
		lines = append(lines, decodeText(d.buf[:end]))
		d.buf = d.buf[index:]
		d.cr = -1
	}
	return lines
}

func (d *lineDecoder) flush() []string {
	if len(d.buf) == 0 {
		return nil
	}
	return d.decode([]byte("\n"))
}

// findDoubleNewlineIndex is the SDK's: the index after the first \n\n,
// \r\r or \r\n\r\n, or -1.
func findDoubleNewlineIndex(b []byte) int {
	for i := 0; i < len(b)-1; i++ {
		if b[i] == '\n' && b[i+1] == '\n' {
			return i + 2
		}
		if b[i] == '\r' && b[i+1] == '\r' {
			return i + 2
		}
		if b[i] == '\r' && b[i+1] == '\n' && i+3 < len(b) && b[i+2] == '\r' && b[i+3] == '\n' {
			return i + 4
		}
	}
	return -1
}

// sseEvent is a ServerSentEvent; hasEvent false is event === null.
type sseEvent struct {
	event    string
	hasEvent bool
	data     string
}

// sseDecoder is the SDK's SSEDecoder.
type sseDecoder struct {
	event    string
	hasEvent bool
	data     []string
}

func (d *sseDecoder) decode(line string) (sseEvent, bool) {
	line = strings.TrimSuffix(line, "\r")
	if line == "" {
		if (!d.hasEvent || d.event == "") && len(d.data) == 0 {
			return sseEvent{}, false
		}
		ev := sseEvent{event: d.event, hasEvent: d.hasEvent, data: strings.Join(d.data, "\n")}
		d.event, d.hasEvent, d.data = "", false, nil
		return ev, true
	}
	if strings.HasPrefix(line, ":") {
		return sseEvent{}, false
	}
	field, value, _ := strings.Cut(line, ":")
	value = strings.TrimPrefix(value, " ")
	switch field {
	case "event":
		d.event, d.hasEvent = value, true
	case "data":
		d.data = append(d.data, value)
	}
	return sseEvent{}, false
}

// sseParser is _iterSSEMessages over raw body chunks.
type sseParser struct {
	data  []byte
	lines *lineDecoder
	sse   sseDecoder
}

func newSSEParser() *sseParser { return &sseParser{lines: newLineDecoder()} }

func (p *sseParser) feedLines(chunk []byte, out []sseEvent) []sseEvent {
	for _, line := range p.lines.decode(chunk) {
		if ev, ok := p.sse.decode(line); ok {
			out = append(out, ev)
		}
	}
	return out
}

// push takes one raw chunk and returns the events it completes.
func (p *sseParser) push(chunk []byte) []sseEvent {
	p.data = append(p.data, chunk...)
	var out []sseEvent
	for {
		i := findDoubleNewlineIndex(p.data)
		if i < 0 {
			break
		}
		part := append([]byte(nil), p.data[:i]...)
		p.data = p.data[i:]
		out = p.feedLines(part, out)
	}
	return out
}

// end is the body's end: the remainder, then the line decoder's flush.
func (p *sseParser) end() []sseEvent {
	var out []sseEvent
	if len(p.data) > 0 {
		out = p.feedLines(p.data, out)
		p.data = nil
	}
	for _, line := range p.lines.flush() {
		if ev, ok := p.sse.decode(line); ok {
			out = append(out, ev)
		}
	}
	return out
}

// chunkReader reads a body on its own goroutine, so a read can be waited
// for with a deadline (withStreamChunkTimeout, readWithTimeout).
type chunkReader struct {
	ch   chan readResult
	quit chan struct{}
}

type readResult struct {
	b   []byte
	err error
}

func newChunkReader(r io.Reader) *chunkReader {
	c := &chunkReader{ch: make(chan readResult), quit: make(chan struct{})}
	go func() {
		for {
			buf := make([]byte, 32<<10)
			n, err := r.Read(buf)
			if n > 0 {
				select {
				case c.ch <- readResult{b: buf[:n]}:
				case <-c.quit:
					return
				}
			}
			if err != nil {
				select {
				case c.ch <- readResult{err: err}:
				case <-c.quit:
				}
				return
			}
		}
	}()
	return c
}

// stop lets the goroutine go once the body is closed.
func (c *chunkReader) stop() { close(c.quit) }
