package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// TestSlRtcBridgeWire: after the welcome the host says hello, then ready
// with its codecs; wrapped bridge messages reach SlOnRtc in order,
// SlSendRtc wraps the other way, and the socket going is a nil message.
func TestSlRtcBridgeWire(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	got := make(chan string, 8)
	srvDone := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer close(srvDone)
		defer c.CloseNow()
		_ = c.Write(ctx, websocket.MessageText, []byte(`{"type":"welcome","engine":"test"}`))
		for i := 0; i < 2; i++ { // hello, ready
			_, b, err := c.Read(ctx)
			if err != nil {
				return
			}
			got <- string(b)
		}
		_ = c.Write(ctx, websocket.MessageText, []byte(`{"type":"rtc_bridge","m":{"t":"create","id":"s1"}}`))
		_ = c.Write(ctx, websocket.MessageText, []byte(`{"type":"rtc_bridge","m":{"t":"close","id":"s1"}}`))
		_, b, err := c.Read(ctx) // the host's reply
		if err != nil {
			return
		}
		got <- string(b)
		c.Close(websocket.StatusNormalClosure, "bye")
	}))
	defer srv.Close()
	ins := make(chan json.RawMessage, 8)
	h := &BrIabHost{URL: "ws" + strings.TrimPrefix(srv.URL, "http")}
	h.SlRtcCodecs = func() []string { return []string{"video/H264"} }
	h.SlOnRtc = func(m json.RawMessage) {
		ins <- m
		if m != nil && strings.Contains(string(m), `"close"`) {
			go func() { _ = h.SlSendRtc(ctx, map[string]any{"t": "state", "id": "s1", "state": "closed"}) }()
		}
	}
	go h.Run(ctx)
	defer h.Close()
	next := func() string {
		select {
		case s := <-got:
			return s
		case <-ctx.Done():
			t.Fatal("timed out")
		}
		return ""
	}
	if s := next(); !strings.Contains(s, `"type":"hello"`) {
		t.Fatalf("first %s", s)
	}
	if s := next(); s != `{"m":{"codecs":["video/H264"],"motion":true,"t":"ready","virtualDisplay":false},"type":"rtc_bridge"}` {
		t.Fatalf("ready %s", s)
	}
	for _, want := range []string{`{"t":"create","id":"s1"}`, `{"t":"close","id":"s1"}`} {
		select {
		case m := <-ins:
			if string(m) != want {
				t.Fatalf("in %s, want %s", m, want)
			}
		case <-ctx.Done():
			t.Fatal("timed out")
		}
	}
	if s := next(); s != `{"m":{"id":"s1","state":"closed","t":"state"},"type":"rtc_bridge"}` {
		t.Fatalf("reply %s", s)
	}
	<-srvDone
	select {
	case m := <-ins:
		if m != nil {
			t.Fatalf("after the socket went: %s", m)
		}
	case <-ctx.Done():
		t.Fatal("no nil message when the socket went")
	}
}

// TestSlRtcBridgeQuiet: an app with no encoder announces nothing.
func TestSlRtcBridgeQuiet(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	got := make(chan string, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		_ = c.Write(ctx, websocket.MessageText, []byte(`{"type":"welcome"}`))
		for {
			rctx, rcancel := context.WithTimeout(ctx, 500*time.Millisecond)
			_, b, err := c.Read(rctx)
			rcancel()
			if err != nil {
				close(got)
				return
			}
			got <- string(b)
		}
	}))
	defer srv.Close()
	h := &BrIabHost{URL: "ws" + strings.TrimPrefix(srv.URL, "http")}
	h.SlRtcCodecs = func() []string { return nil }
	h.SlOnRtc = func(json.RawMessage) {}
	go h.Run(ctx)
	defer h.Close()
	var msgs []string
	for s := range got {
		msgs = append(msgs, s)
	}
	if len(msgs) != 1 || !strings.Contains(msgs[0], "hello") {
		t.Fatalf("sent %v", msgs)
	}
}
