package ai

import (
	"io"
	"iter"
	"net/http"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

// UIMessageStreamHeaders is UI_MESSAGE_STREAM_HEADERS.
var UIMessageStreamHeaders = map[string]string{
	"content-type":                  "text/event-stream",
	"cache-control":                 "no-cache",
	"connection":                    "keep-alive",
	"x-vercel-ai-ui-message-stream": "v1",
	"x-accel-buffering":             "no",
}

// SSEDone is the JsonToSseTransformStream trailer.
const SSEDone = "data: [DONE]\n\n"

// JSONToSSE renders one JsonToSseTransformStream event: "data: <json>\n\n".
func JSONToSSE(v any) (string, error) {
	b, err := jsjson.Marshal(v)
	if err != nil {
		return "", err
	}
	return "data: " + string(b) + "\n\n", nil
}

// UIMessageStreamToSSE mirrors stream.pipeThrough(new
// JsonToSseTransformStream()): one event per chunk, then the [DONE]
// trailer. A stream error is passed on without the trailer.
func UIMessageStreamToSSE(stream iter.Seq2[UIMessageChunk, error]) iter.Seq2[string, error] {
	return func(yield func(string, error) bool) {
		for c, err := range stream {
			if err != nil {
				yield("", err)
				return
			}
			s, err := JSONToSSE(c)
			if err != nil {
				yield("", err)
				return
			}
			if !yield(s, nil) {
				return
			}
		}
		yield(SSEDone, nil)
	}
}

// SetUIMessageStreamHeaders writes UI_MESSAGE_STREAM_HEADERS onto h, with
// extra headers taking precedence (prepareHeaders).
func SetUIMessageStreamHeaders(h http.Header, extra map[string]string) {
	for k, v := range UIMessageStreamHeaders {
		if _, ok := lookupHeader(extra, k); !ok {
			h.Set(k, v)
		}
	}
	for k, v := range extra {
		h.Set(k, v)
	}
}

func lookupHeader(m map[string]string, k string) (string, bool) {
	ck := http.CanonicalHeaderKey(k)
	for mk, v := range m {
		if http.CanonicalHeaderKey(mk) == ck {
			return v, true
		}
	}
	return "", false
}

// UIMessageStreamResponseInit is UIMessageStreamResponseInit.
type UIMessageStreamResponseInit struct {
	Status  int // default 200
	Headers map[string]string
}

// PipeUIMessageStreamToResponse mirrors pipeUIMessageStreamToResponse: it
// writes the headers and status, then each SSE event, flushing after each.
// It returns the stream's error (the response then ends without [DONE]) or
// the first write error.
func PipeUIMessageStreamToResponse(w http.ResponseWriter, stream iter.Seq2[UIMessageChunk, error], init UIMessageStreamResponseInit) error {
	SetUIMessageStreamHeaders(w.Header(), init.Headers)
	status := init.Status
	if status == 0 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	flusher, _ := w.(http.Flusher)
	if flusher != nil {
		flusher.Flush()
	}
	for s, err := range UIMessageStreamToSSE(stream) {
		if err != nil {
			return err
		}
		if _, err := io.WriteString(w, s); err != nil {
			return err
		}
		if flusher != nil {
			flusher.Flush()
		}
	}
	return nil
}

// ParseUIMessageStream mirrors parseJsonEventStream with the UI message
// chunk schema (no schema validation): it decodes an SSE body into chunks,
// skipping [DONE]. A read or JSON error ends the stream.
func ParseUIMessageStream(r io.Reader) iter.Seq2[UIMessageChunk, error] {
	return func(yield func(UIMessageChunk, error) bool) {
		for ev := range providerutils.ParseJSONEventStream[UIMessageChunk](r) {
			if ev.Err != nil {
				yield(UIMessageChunk{}, ev.Err)
				return
			}
			if !yield(ev.Value, nil) {
				return
			}
		}
	}
}
