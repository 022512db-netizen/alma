package mobilerelay

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/relaye2e"
)

func TestRTCChunksRoundTrip(t *testing.T) {
	big := bytes.Repeat([]byte("0123456789abcdef"), 5000) // 80000 bytes: 5 chunks
	for _, tc := range []struct {
		data []byte
		kind byte
	}{
		{[]byte(`{"t":"hi"}`), rtcKindText},
		{big, rtcKindBinary},
		{big[:rtcChunkBytes-1], rtcKindBinary}, // exactly one full chunk
		{nil, rtcKindBinary},
	} {
		var chunks [][]byte
		if err := rtcSendChunks(tc.kind, tc.data, func(c []byte) error { chunks = append(chunks, c); return nil }); err != nil {
			t.Fatal(err)
		}
		want := (len(tc.data) + rtcChunkBytes - 2) / (rtcChunkBytes - 1)
		if want == 0 {
			want = 1
		}
		if len(chunks) != want {
			t.Fatalf("%d bytes in %d chunks, want %d", len(tc.data), len(chunks), want)
		}
		var a rtcAssembler
		var got []byte
		var text bool
		for i, c := range chunks {
			if len(c) > rtcChunkBytes {
				t.Fatalf("chunk of %d bytes", len(c))
			}
			d, tx, ctrl, err := a.push(c)
			if err != nil || ctrl != 0 {
				t.Fatalf("push: %v %d", err, ctrl)
			}
			if (d != nil) != (i == len(chunks)-1) {
				t.Fatalf("message at chunk %d of %d", i, len(chunks))
			}
			got, text = d, tx
		}
		if !bytes.Equal(got, tc.data) || text != (tc.kind == rtcKindText) {
			t.Fatalf("round trip of %d bytes: %d bytes, text %v", len(tc.data), len(got), text)
		}
	}

	var a rtcAssembler
	if d, _, ctrl, err := a.push([]byte{rtcKindPing, 'x'}); err != nil || ctrl != rtcKindPing || string(d) != "x" {
		t.Fatalf("ping: %q %d %v", d, ctrl, err)
	}
	if _, _, _, err := a.push([]byte{0x09}); err == nil {
		t.Fatal("unknown kind taken")
	}
	if _, _, _, err := a.push(nil); err == nil {
		t.Fatal("empty message taken")
	}
	if _, _, _, err := a.push([]byte{rtcKindBinary | rtcKindMore, 1}); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := a.push([]byte{rtcKindText, 2}); err == nil {
		t.Fatal("a text chunk inside a binary message taken")
	}
	var pong [][]byte
	_ = rtcSendChunks(rtcKindPong, []byte("x"), func(c []byte) error { pong = append(pong, c); return nil })
	if len(pong) != 1 || !bytes.Equal(pong[0], []byte{rtcKindPong, 'x'}) {
		t.Fatalf("pong %q", pong)
	}
}

func TestRTCAnswerJSON(t *testing.T) {
	ctx := context.Background()
	if st, _ := rtcAnswerJSON(ctx, []byte(`{}`), nil); st != 400 {
		t.Fatalf("no sdp: %d", st)
	}
	if st, _ := rtcAnswerJSON(ctx, []byte(`{"sdp":"v=0"}`), nil); st != 404 {
		t.Fatalf("off: %d", st)
	}
	if st, _ := rtcAnswerJSON(ctx, []byte(`{"sdp":"v=0"}`), func(context.Context, string) (string, error) { return "", errRTCBusy }); st != 503 {
		t.Fatalf("busy: %d", st)
	}
	st, text := rtcAnswerJSON(ctx, []byte(`{"sdp":"v=0"}`), func(_ context.Context, o string) (string, error) { return "answer to " + o, nil })
	if st != 200 || text != `{"sdp":"answer to v=0"}` {
		t.Fatalf("answer: %d %s", st, text)
	}
	// The relay's host answers with the syncer's LAN direct, off without one.
	h := &bridgeHost{owner: &Runtime{}}
	if st, _ := h.RTC(ctx, []byte(`{"sdp":"v=0"}`)); st != 404 {
		t.Fatalf("bridge without LAN direct: %d", st)
	}
	s := NewSyncer(SyncerConfig{Relay: NewRuntime(RuntimeConfig{})})
	if st, _ := s.cfg.Relay.host.(*bridgeHost).RTC(ctx, []byte(`{"sdp":"v=0"}`)); st != 404 {
		t.Fatalf("syncer without LAN direct: %d", st)
	}
}

// rtcPhone is the phone's side of WebRTC direct: the offerer, its data
// channel and an E2E initiator on it.
type rtcPhone struct {
	pc     *webrtc.PeerConnection
	dc     *webrtc.DataChannel
	s      *relaye2e.Session
	frames chan *jsonx.Object
	pongs  chan []byte
	ready  chan struct{}
	errs   chan string
}

func newRTCPhone(t *testing.T) (*rtcPhone, string) {
	t.Helper()
	pc, err := rtcAPI().NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	dc, err := pc.CreateDataChannel(rtcLabel, nil)
	if err != nil {
		t.Fatal(err)
	}
	offer, err := pc.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	gathered := webrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	<-gathered
	return &rtcPhone{pc: pc, dc: dc, frames: make(chan *jsonx.Object, 256), pongs: make(chan []byte, 4), ready: make(chan struct{}), errs: make(chan string, 8)}, pc.LocalDescription().SDP
}

// start runs the handshake once the channel opens.
func (p *rtcPhone) start(t *testing.T, code string) {
	t.Helper()
	var once sync.Once
	p.s = relaye2e.NewSession(relaye2e.Options{
		Role: relaye2e.Initiator, Code: code, StreamedBodies: true, ResponseWindow: true,
		Send: func(data []byte, text bool) {
			kind := byte(rtcKindBinary)
			if text {
				kind = rtcKindText
			}
			_ = rtcSendChunks(kind, data, p.dc.Send)
		},
		OnReady: func() { once.Do(func() { close(p.ready) }) },
		OnFrame: func(f *jsonx.Object) { p.frames <- f },
		OnError: func(msg string) { p.errs <- msg },
	})
	var asm rtcAssembler
	p.dc.OnMessage(func(m webrtc.DataChannelMessage) {
		data, text, ctrl, err := asm.push(m.Data)
		switch {
		case err != nil:
			p.errs <- err.Error()
		case ctrl == rtcKindPong:
			p.pongs <- data
		case data != nil:
			p.s.OnMessage(data, text)
		}
	})
	opened := make(chan struct{})
	p.dc.OnOpen(func() { close(opened) })
	select {
	case <-opened:
	case <-time.After(10 * time.Second):
		t.Fatal("data channel never opened")
	}
	if err := p.s.Start(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-p.ready:
	case m := <-p.errs:
		t.Fatalf("phone: %s", m)
	case <-time.After(10 * time.Second):
		t.Fatal("handshake never finished")
	}
}

func (p *rtcPhone) next(t *testing.T, typ string) *jsonx.Object {
	t.Helper()
	for {
		select {
		case f := <-p.frames:
			if f.Val("t") == typ {
				return f
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("no inner %s", typ)
		}
	}
}

func TestRTCDirectTunnel(t *testing.T) {
	lanFixture(t)
	oldServers := rtcICEServers
	rtcICEServers = nil // host candidates only: no STUN from a test
	t.Cleanup(func() { rtcICEServers = oldServers })
	logFile := filepath.Join(t.TempDir(), "mobile-relay.log")
	lg := &Logger{}
	lg.SetFile(logFile)
	t.Cleanup(func() { lg.SetFile("") }) // Windows can't remove an open file
	l := NewLanDirect(LanDirectConfig{Code: "rtc-code", LocalAddr: localServer(t), Host: &fakeHost{}, Log: lg})
	if err := l.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l.Stop)

	// The offer goes through a tunnel the phone already has (here the LAN
	// socket; on the road, the relay), as POST /__alma_rtc__.
	lp := dialLanPhone(t, l.Port(), "rtc-code")
	select {
	case <-lp.ready:
	case <-time.After(5 * time.Second):
		t.Fatal("LAN handshake never finished")
	}
	p, offer := newRTCPhone(t)
	body, _ := json.Marshal(map[string]string{"sdp": offer})
	lp.s.SendFrame(frameOf("t", "hreq", "id", "1", "method", "POST", "path", rtcSignalPath, "headers", jsonx.NewObject(), "b", body))
	if f := lp.next(t, "hres"); f.Val("status") != 200.0 {
		t.Fatalf("offer answered %s", jsonx.Marshal(f))
	}
	var answer []byte
	for {
		f := <-lp.frames
		if f.Val("t") == "hend" {
			break
		}
		if f.Val("t") == "hchunk" {
			answer = append(answer, f.Val("b").([]byte)...)
		}
	}
	var out struct {
		SDP string `json:"sdp"`
	}
	if err := json.Unmarshal(answer, &out); err != nil || !strings.Contains(out.SDP, "a=candidate") {
		t.Fatalf("answer %q: %v", answer, err)
	}
	if err := p.pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: out.SDP}); err != nil {
		t.Fatal(err)
	}
	p.start(t, "rtc-code")
	waitLog(t, logFile, "WebRTC direct: phone's data channel open")

	// Requests reach the local API over the data channel.
	p.s.SendFrame(frameOf("t", "hreq", "id", "2", "method", "GET", "path", "/hello", "headers", jsonx.NewObject()))
	p.next(t, "hres")
	if b := p.next(t, "hchunk").Val("b").([]byte); !strings.HasPrefix(string(b), "hi ") {
		t.Fatalf("hello %q", b)
	}
	p.next(t, "hend")
	// A body bigger than a chunk goes up in pieces and comes back whole.
	big := bytes.Repeat([]byte("x"), 100_000)
	p.s.SendFrame(frameOf("t", "hreq", "id", "3", "method", "POST", "path", "/echo", "headers", jsonx.NewObject(), "b", big))
	p.next(t, "hres")
	var echoed []byte
	for done := false; !done; {
		select {
		case f := <-p.frames:
			switch f.Val("t") {
			case "hchunk":
				echoed = append(echoed, f.Val("b").([]byte)...)
			case "hend":
				done = true
			}
		case <-time.After(10 * time.Second):
			t.Fatal("echo never ended")
		}
	}
	if !bytes.Equal(echoed, big) {
		t.Fatalf("echoed %d bytes of %d", len(echoed), len(big))
	}
	// The ping is answered.
	if err := p.dc.Send([]byte{rtcKindPing, 7}); err != nil {
		t.Fatal(err)
	}
	select {
	case b := <-p.pongs:
		if !bytes.Equal(b, []byte{7}) {
			t.Fatalf("pong %v", b)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no pong")
	}
	l.mu.Lock()
	n := len(l.rtc)
	l.mu.Unlock()
	if n != 1 {
		t.Fatalf("%d peers", n)
	}
	_ = p.pc.Close()
	waitLog(t, logFile, "WebRTC direct: phone left after")
	deadline := time.Now().Add(5 * time.Second)
	for {
		l.mu.Lock()
		n = len(l.rtc)
		l.mu.Unlock()
		if n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("peer kept after the phone left")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestRTCDirectDropsPeerWithoutHandshake(t *testing.T) {
	lanFixture(t)
	oldServers, oldDeadline := rtcICEServers, lanHandshakeDeadline
	rtcICEServers, lanHandshakeDeadline = nil, 300*time.Millisecond
	t.Cleanup(func() { rtcICEServers, lanHandshakeDeadline = oldServers, oldDeadline })
	l := NewLanDirect(LanDirectConfig{Code: "c", LocalAddr: localServer(t), Host: &fakeHost{}, Log: &Logger{}})
	t.Cleanup(l.Stop)
	for i := 0; i < rtcMaxConnections+2; i++ {
		_, offer := newRTCPhone(t)
		if _, err := l.AnswerRTC(context.Background(), offer); err != nil {
			t.Fatalf("offer %d: %v", i, err)
		}
		l.mu.Lock()
		n := len(l.rtc)
		l.mu.Unlock()
		if n > rtcMaxConnections {
			t.Fatalf("%d peers kept", n)
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		l.mu.Lock()
		n := len(l.rtc)
		l.mu.Unlock()
		if n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d peers outlived the handshake deadline", n)
		}
		time.Sleep(20 * time.Millisecond)
	}
	l.Stop()
	if _, err := l.AnswerRTC(context.Background(), "v=0"); err != errRTCOff {
		t.Fatalf("after stop: %v", err)
	}
}
