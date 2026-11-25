package turns

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

// The fetch wrappers streamTurn's model has (server.ts getAIModel: the
// openaiNetworkFetch SSE sanitizer, and the SSE activity feed of the
// inactivity watchdog). getAIModel's custom case does not ask for streamed
// usage (that is ai-model.ts's, for utility calls), so neither does Go.

// withSSE sanitizes event streams and reports transport activity: every
// non-empty line that is not a keepalive (isKeepaliveSSELine) is activity; a
// data line holding non-object JSON becomes a
// comment, and a chat.completion.chunk without choices gets "choices": [].
//
// debug (optional) is the SSE debug stream: while it is active, every
// non-empty raw line goes to it before any change (emitSSEDebug(line, 'api')).
func withSSE(base providerutils.FetchFunc, onActivity func(), debug SSEDebugSink) providerutils.FetchFunc {
	return func(req *http.Request) (*http.Response, error) {
		resp, err := base(req)
		if err != nil || resp == nil || resp.Body == nil {
			return resp, err
		}
		if strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
			resp.Body = &sseFix{src: resp.Body, br: bufio.NewReaderSize(resp.Body, 64*1024), onActivity: onActivity, debug: debug}
		}
		return resp, nil
	}
}

type sseFix struct {
	src        io.ReadCloser
	br         *bufio.Reader
	out        bytes.Buffer
	err        error
	onActivity func()
	debug      SSEDebugSink
}

// SSEDebugSink is Node's SSE debug stream as Go reaches it (threads.Service).
type SSEDebugSink interface {
	SSEDebugActive() bool
	SSEDebug(lines []string)
}

func (s *sseFix) Read(p []byte) (int, error) {
	var debugLines []string
	debugOn := s.debug != nil && s.debug.SSEDebugActive()
	for s.out.Len() == 0 && s.err == nil || s.err == nil && s.lineBuffered() {
		line, err := s.br.ReadBytes('\n')
		if len(line) > 0 {
			// Node splits on "\n" and reports each complete, non-empty line.
			if debugOn && err == nil && len(line) > 1 {
				debugLines = append(debugLines, string(line[:len(line)-1]))
			}
			s.out.Write(fixSSELine(line, s.onActivity))
		}
		if err != nil {
			s.err = err
		}
	}
	if len(debugLines) > 0 {
		s.debug.SSEDebug(debugLines)
	}
	if s.out.Len() > 0 {
		return s.out.Read(p)
	}
	return 0, s.err
}

func (s *sseFix) Close() error { return s.src.Close() }

// lineBuffered: a whole line is already read from the network (more lines of
// the same chunk go out in the same debug batch).
func (s *sseFix) lineBuffered() bool {
	n := s.br.Buffered()
	if n == 0 {
		return false
	}
	b, _ := s.br.Peek(n)
	return bytes.IndexByte(b, '\n') >= 0
}

func fixSSELine(line []byte, onActivity func()) []byte {
	content := bytes.TrimRight(line, "\r\n")
	ending := line[len(content):]
	// A gateway's keepalive is not data: Magpie sends one every few seconds
	// while its upstream is quiet, so counting it kept a turn whose upstream
	// had hung "thinking" until the user restarted Alma (network.ts 0140dcd95).
	if len(bytes.TrimSpace(content)) > 0 && onActivity != nil && !isKeepaliveSSELine(content) {
		onActivity()
	}
	if !bytes.HasPrefix(content, []byte("data:")) {
		return line
	}
	payload := bytes.TrimSpace(content[len("data:"):])
	if len(payload) == 0 {
		return line
	}
	v, err := jsjson.Decode(payload)
	if err != nil {
		return line // [DONE] and malformed lines are the parser's business
	}
	o, ok := v.(*jsjson.Object)
	if !ok || o == nil {
		return append([]byte(": dropped non-object data"), ending...)
	}
	if obj, _ := o.Get("object"); obj == "chat.completion.chunk" && !o.Has("choices") {
		o.Set("choices", []any{})
		b, err := jsjson.Marshal(o)
		if err != nil {
			return line
		}
		out := append([]byte("data: "), b...)
		return append(out, ending...)
	}
	return line
}

// keepaliveSSETypes are network.ts KEEPALIVE_SSE_TYPES: event types that only
// say the connection is open, never that the model produced anything.
var keepaliveSSETypes = map[string]bool{"ping": true, "keepalive": true, "keep-alive": true, "heartbeat": true, "response.created": true, "response.in_progress": true}

var keepaliveTypeRe = regexp.MustCompile(`"type"\s*:\s*"(?:ping|keepalive|keep-alive|heartbeat|response\.created|response\.in_progress)"`)

// isKeepaliveSSELine is network.ts isKeepaliveSSELine: a comment
// (`: keepalive`), or the event:/data: line of a ping (Anthropic's ping, the
// Responses API's repeated response.in_progress).
func isKeepaliveSSELine(line []byte) bool {
	switch {
	case bytes.HasPrefix(line, []byte(":")):
		return true
	case bytes.HasPrefix(line, []byte("event:")):
		return keepaliveSSETypes[strings.TrimSpace(string(line[len("event:"):]))]
	case !bytes.HasPrefix(line, []byte("data:")):
		return false
	}
	data := bytes.TrimSpace(line[len("data:"):])
	// Every Responses delta has a "type": parse only lines that name a keepalive one.
	if !bytes.HasPrefix(data, []byte("{")) || !keepaliveTypeRe.Match(data) {
		return false
	}
	var v struct {
		Type any `json:"type"`
	}
	if json.Unmarshal(data, &v) != nil {
		return false
	}
	t, ok := v.Type.(string)
	return ok && keepaliveSSETypes[t]
}

// SSESanitizer is openaiNetworkFetch's event-stream fix with no activity
// feed and no SSE debug stream (the tool model's fetch, internal/toolgen).
func SSESanitizer(base providerutils.FetchFunc) providerutils.FetchFunc {
	return withSSE(base, nil, nil)
}
