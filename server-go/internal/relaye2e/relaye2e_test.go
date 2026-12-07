package relaye2e

import (
	"bytes"
	"crypto/ecdh"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// Vectors recorded from src/lib/relayE2E (WebCrypto under Node) with fixed
// keys (d = 0x11…, 0x22…) and nonces (0x03…, 0x04…).
const (
	vCode    = "ct-code-0123456789abcdefghijklmnopqrstuvwxyzAB"
	vRouting = "7HEtZtvmszh7Y5v3QlxiHw"
	vProof   = "1JcQddrPu7BFQRvHYMKHtW16iLTlimJWqUZeO2F1WfM"
	vCR      = "31a06afc3a3f265b81f71aeb82dfef82fa714f2cef3b1a3b3aa6a5917964ef31"
	vCI      = "2822913a91e4b3ca19d0abc68a532e68a12e78a373cccb79d992a2b8f79e191e"
	vSeal0   = "000000000000000000000000d6c67f91c073025f49f2dde2feeb65427f47e5ee50"
	vSeal1   = "000000000000000000000001b148d62be87fccc016c4dfee781c16e921cb4a8c2006"
)

func unhex(t *testing.T, s string) []byte {
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func fixedKey(t *testing.T, b byte) *ecdh.PrivateKey {
	k, err := ecdh.P256().NewPrivateKey(bytes.Repeat([]byte{b}, 32))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestCryptoVectors(t *testing.T) {
	if got := DeriveRoutingToken(vCode); got != vRouting {
		t.Fatalf("routing %s", got)
	}
	nI, nR := bytes.Repeat([]byte{3}, 16), bytes.Repeat([]byte{4}, 16)
	if got := PairingReplacedProof(vCode, nI); got != vProof {
		t.Fatalf("proof %s", got)
	}
	ki, kr := fixedKey(t, 0x11), fixedKey(t, 0x22)
	for _, side := range []struct {
		priv *ecdh.PrivateKey
		peer []byte
	}{{kr, ki.PublicKey().Bytes()}, {ki, kr.PublicKey().Bytes()}} {
		keys, err := DeriveSessionKeys(DeriveParams{
			Private: side.priv, PeerPublicRaw: side.peer, Code: vCode,
			InitiatorPublicRaw: ki.PublicKey().Bytes(), ResponderPublicRaw: kr.PublicKey().Bytes(),
			InitiatorNonce: nI, ResponderNonce: nR,
		})
		if err != nil {
			t.Fatal(err)
		}
		if hex.EncodeToString(keys.ConfirmResponder) != vCR || hex.EncodeToString(keys.ConfirmInitiator) != vCI {
			t.Fatalf("confirm tags differ")
		}
		s, _ := NewAeadStream(keys.S2C)
		if got := hex.EncodeToString(s.Seal([]byte("hello"))); got != vSeal0 {
			t.Fatalf("seal0 %s", got)
		}
		if got := hex.EncodeToString(s.Seal([]byte("world!"))); got != vSeal1 {
			t.Fatalf("seal1 %s", got)
		}
		o, _ := NewAeadStream(keys.S2C)
		if pt, err := o.Open(unhex(t, vSeal1)); err != nil || string(pt) != "world!" {
			t.Fatalf("open %q %v", pt, err)
		}
		if _, err := o.Open([]byte{1, 2}); err == nil || err.Error() != "E2E frame too short" {
			t.Fatalf("short frame: %v", err)
		}
	}
}

func obj(kv ...any) *jsonx.Object {
	o := jsonx.NewObject()
	for i := 0; i < len(kv); i += 2 {
		o.Set(kv[i].(string), kv[i+1])
	}
	return o
}

func TestFrameVectors(t *testing.T) {
	headers := obj("content-type", "application/json", "x-a", "b")
	cases := []struct {
		name string
		f    *jsonx.Object
		bin  bool
		want string
	}{
		{"hchunkBin", obj("t", "hchunk", "id", "a1", "b", []byte{0, 1, 255}), true, "00000000207b2274223a22686368756e6b222c226964223a226131222c2224223a2262227d0001ff"},
		{"hchunkJson", obj("t", "hchunk", "id", "a1", "b", []byte{0, 1, 255}), false, "7b2274223a22686368756e6b222c226964223a226131222c2262223a224141485f227d"},
		{"wmsgBin", obj("t", "wmsg", "id", "w", "s", "héllo <&>  "), true, "000000001d7b2274223a22776d7367222c226964223a2277222c2224223a2273227d68c3a96c6c6f203c263e20e280a8"},
		{"wmsgJson", obj("t", "wmsg", "id", "w", "s", "héllo <&>  "), false, "7b2274223a22776d7367222c226964223a2277222c2273223a2268c3a96c6c6f203c263e20e280a8227d"},
		{"hres", obj("t", "hres", "id", "7", "status", 200.0, "headers", headers), true, "7b2274223a2268726573222c226964223a2237222c22737461747573223a3230302c2268656164657273223a7b22636f6e74656e742d74797065223a226170706c69636174696f6e2f6a736f6e222c22782d61223a2262227d7d"},
		{"wclose", obj("t", "wclose", "id", "7", "code", 1000.0, "reason", ""), true, "7b2274223a2277636c6f7365222c226964223a2237222c22636f6465223a313030302c22726561736f6e223a22227d"},
	}
	for _, c := range cases {
		got := EncodeInnerFrame(c.f, c.bin)
		if hex.EncodeToString(got) != c.want {
			t.Errorf("%s: %x", c.name, got)
			continue
		}
		back, err := DecodeInnerFrame(got)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if b, ok := c.f.Val("b").([]byte); ok && !bytes.Equal(back.Val("b").([]byte), b) {
			t.Errorf("%s: b round trip", c.name)
		}
		if s, ok := c.f.Val("s").(string); ok && back.Val("s") != s {
			t.Errorf("%s: s round trip %q", c.name, back.Val("s"))
		}
	}
	if _, err := DecodeInnerFrame([]byte{0, 0, 0}); err == nil || err.Error() != "E2E frame header truncated" {
		t.Fatalf("truncated: %v", err)
	}
	if _, err := DecodeInnerFrame([]byte{0, 0, 0, 0, 9, '{'}); err == nil {
		t.Fatalf("header past the end")
	}
	if f, err := DecodeInnerFrame([]byte(`7`)); err != nil || f.Len() != 0 {
		t.Fatalf("non-object: %v %v", f, err)
	}
}

// pipe wires an initiator straight to a responder.
type pipe struct {
	mu                 sync.Mutex
	ini, resp          *Session
	iniFrames, rFrames []*jsonx.Object
	iniErr, rErr       []string
	wire               []string // what the relay would see
	queue              []func()
	pumping            bool
	// dropSealed loses the next sealed frames from the responder, as a
	// relay link that drops and resumes may.
	dropSealed int
}

// deliver queues a message and drains the queue unless a drain is already
// running higher up the stack: like a socket, a send never re-enters the
// sender before it returns.
func (p *pipe) deliver(f func()) {
	p.queue = append(p.queue, f)
	if p.pumping {
		return
	}
	p.pumping = true
	for len(p.queue) > 0 {
		next := p.queue[0]
		p.queue = p.queue[1:]
		next()
	}
	p.pumping = false
}

func newPipe(code, respCode string, iniOpt, respOpt Options) *pipe {
	p := &pipe{}
	iniOpt.Role, iniOpt.Code = Initiator, code
	respOpt.Role, respOpt.Code = Responder, respCode
	iniOpt.Send = func(d []byte, text bool) {
		p.mu.Lock()
		p.wire = append(p.wire, string(d))
		p.mu.Unlock()
		p.deliver(func() { p.resp.OnMessage(d, text) })
	}
	respOpt.Send = func(d []byte, text bool) {
		p.mu.Lock()
		p.wire = append(p.wire, string(d))
		lost := !text && p.dropSealed > 0
		if lost {
			p.dropSealed--
		}
		p.mu.Unlock()
		if lost {
			return
		}
		p.deliver(func() { p.ini.OnMessage(d, text) })
	}
	iniOpt.OnFrame = func(f *jsonx.Object) { p.iniFrames = append(p.iniFrames, f) }
	respOpt.OnFrame = func(f *jsonx.Object) { p.rFrames = append(p.rFrames, f) }
	iniOpt.OnError = func(m string) { p.iniErr = append(p.iniErr, m) }
	respOpt.OnError = func(m string) { p.rErr = append(p.rErr, m) }
	p.ini, p.resp = NewSession(iniOpt), NewSession(respOpt)
	return p
}

func TestSessionRoundTrip(t *testing.T) {
	p := newPipe(vCode, vCode, Options{StreamedBodies: true, ResponseWindow: true}, Options{StreamedBodies: true})
	// Queued before the handshake: flushed in order once ready.
	p.resp.SendFrame(obj("t", "early", "id", "1"))
	if err := p.ini.Start(); err != nil {
		t.Fatal(err)
	}
	if !p.ini.IsReady() || !p.resp.IsReady() {
		t.Fatalf("not ready: %v %v", p.iniErr, p.rErr)
	}
	if !p.resp.UsesBinaryFrames() || !p.resp.UsesStreamedBodies() || p.resp.UsesResponseWindow() || p.ini.UsesResponseWindow() {
		t.Fatalf("negotiation")
	}
	if !strings.HasPrefix(p.wire[1], `{"t":"hi","epk":"`) || !strings.HasSuffix(p.wire[1], `,"bin":1,"sb":1}`) {
		t.Fatalf("responder hi: %s", p.wire[1])
	}
	p.ini.SendFrame(obj("t", "hreq", "id", "2", "method", "GET", "path", "/api/x", "headers", obj()))
	p.resp.SendFrame(obj("t", "hchunk", "id", "2", "b", []byte("secret-body")))
	if len(p.rFrames) != 1 || p.rFrames[0].Val("path") != "/api/x" {
		t.Fatalf("responder frames %v", p.rFrames)
	}
	if len(p.iniFrames) != 2 || p.iniFrames[0].Val("t") != "early" || string(p.iniFrames[1].Val("b").([]byte)) != "secret-body" {
		t.Fatalf("initiator frames %v", p.iniFrames)
	}
	for _, w := range p.wire {
		if strings.Contains(w, "secret-body") || strings.Contains(w, "/api/x") || strings.Contains(w, vCode) {
			t.Fatalf("plaintext on the wire: %q", w)
		}
	}
}

func TestSessionWrongCode(t *testing.T) {
	p := newPipe(vCode, "other-code", Options{}, Options{})
	_ = p.ini.Start()
	if p.ini.IsReady() || len(p.iniErr) != 1 || p.iniErr[0] != authFailed {
		t.Fatalf("initiator: %v", p.iniErr)
	}
	if len(p.rErr) != 1 || p.rErr[0] != "Peer rejected handshake: auth-failed" {
		t.Fatalf("responder: %v", p.rErr)
	}
}

func TestSessionRetired(t *testing.T) {
	p := newPipe(vCode, vCode, Options{}, Options{Retired: true})
	_ = p.ini.Start()
	if len(p.rErr) != 1 || p.rErr[0] != PairingReplaced {
		t.Fatalf("responder: %v", p.rErr)
	}
	if len(p.iniErr) != 1 || p.iniErr[0] != PairingReplacedError {
		t.Fatalf("initiator: %v", p.iniErr)
	}
	if !strings.HasPrefix(p.wire[1], `{"t":"err","message":"pairing-replaced","proof":"`) {
		t.Fatalf("wire: %s", p.wire[1])
	}
	// A proof made with another code is only a rejection.
	q := newPipe(vCode, "another", Options{}, Options{Retired: true})
	_ = q.ini.Start()
	if len(q.iniErr) != 1 || q.iniErr[0] != "Peer rejected handshake: pairing-replaced" {
		t.Fatalf("forged: %v", q.iniErr)
	}
}

func TestSessionJSONFrames(t *testing.T) {
	p := newPipe(vCode, vCode, Options{NoBinaryFrames: true}, Options{})
	_ = p.ini.Start()
	if p.resp.UsesBinaryFrames() || strings.Contains(p.wire[1], `"bin"`) {
		t.Fatalf("binary agreed with a JSON-only phone")
	}
	p.resp.SendFrame(obj("t", "wmsg", "id", "1", "s", "x"))
	if len(p.iniFrames) != 1 || p.iniFrames[0].Val("s") != "x" {
		t.Fatalf("%v", p.iniFrames)
	}
	// Garbage after the handshake fails the session once.
	p.resp.OnMessage([]byte("not sealed at all"), false)
	p.resp.OnMessage([]byte("again"), false)
	if len(p.rErr) != 1 {
		t.Fatalf("errors: %v", p.rErr)
	}
}

func TestSessionStrictOrder(t *testing.T) {
	p := newPipe(vCode, vCode, Options{StrictOrder: true}, Options{StrictOrder: true})
	_ = p.ini.Start()
	if !p.ini.UsesStrictOrder() || !p.resp.UsesStrictOrder() || !strings.HasSuffix(p.wire[1], `,"bin":1,"so":1}`) {
		t.Fatalf("negotiation: %s", p.wire[1])
	}
	p.resp.SendFrame(obj("t", "wmsg", "id", "1", "s", "a"))
	p.dropSealed = 1
	p.resp.SendFrame(obj("t", "wmsg", "id", "1", "s", "lost"))
	p.resp.SendFrame(obj("t", "wmsg", "id", "1", "s", "c"))
	if len(p.iniFrames) != 1 || len(p.iniErr) != 1 || p.iniErr[0] != "E2E frame out of order (expected #1, got #2)" {
		t.Fatalf("a lost frame must fail the session: frames=%d errs=%v", len(p.iniFrames), p.iniErr)
	}

	// Without it on both sides, the loss goes unnoticed, as before.
	for _, o := range [][2]Options{{{}, {}}, {{StrictOrder: true}, {}}, {{}, {StrictOrder: true}}} {
		q := newPipe(vCode, vCode, o[0], o[1])
		_ = q.ini.Start()
		if q.ini.UsesStrictOrder() || q.resp.UsesStrictOrder() || strings.Contains(q.wire[1], `"so"`) {
			t.Fatalf("strict order agreed with %v: %s", o, q.wire[1])
		}
		q.dropSealed = 1
		q.resp.SendFrame(obj("t", "wmsg", "id", "1", "s", "lost"))
		q.resp.SendFrame(obj("t", "wmsg", "id", "1", "s", "b"))
		if len(q.iniFrames) != 1 || len(q.iniErr) != 0 {
			t.Fatalf("frames=%d errs=%v", len(q.iniFrames), q.iniErr)
		}
	}
}

// The replay window (yetone/alma-relay#2): a frame the relay sends again,
// or one older than the window, is dropped without failing the session;
// reordering inside the window and gaps are let through.
func TestAeadStreamReplayWindow(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	tx, _ := NewAeadStream(key)
	rx, _ := NewAeadStream(key)
	var sealed [][]byte
	for i := 0; i < ReplayWindowSize+10; i++ {
		sealed = append(sealed, tx.Seal([]byte{byte(i)}))
	}
	open := func(i int) error {
		pt, err := rx.Open(sealed[i])
		if err == nil && (len(pt) != 1 || pt[0] != byte(i)) {
			t.Fatalf("frame %d opened as %v", i, pt)
		}
		return err
	}
	// In order.
	for i := 0; i < 3; i++ {
		if err := open(i); err != nil {
			t.Fatalf("in order %d: %v", i, err)
		}
	}
	// Duplicate.
	if err := open(1); !errors.Is(err, ErrReplayed) {
		t.Fatalf("duplicate: %v", err)
	}
	// Reordered inside the window: 5 before 4, each accepted once.
	if err := open(5); err != nil {
		t.Fatalf("5: %v", err)
	}
	if err := open(4); err != nil {
		t.Fatalf("4 after 5: %v", err)
	}
	if err := open(4); !errors.Is(err, ErrReplayed) {
		t.Fatalf("4 again: %v", err)
	}
	if err := open(5); !errors.Is(err, ErrReplayed) {
		t.Fatalf("5 again: %v", err)
	}
	// A gap (3 never came) is fine; 3 itself is still inside the window.
	if err := open(ReplayWindowSize + 2); err != nil {
		t.Fatalf("gap: %v", err)
	}
	if err := open(3); err != nil {
		t.Fatalf("late 3 inside the window: %v", err)
	}
	// Too old: more than a window behind the newest.
	if err := open(2); !errors.Is(err, ErrReplayed) {
		t.Fatalf("too old: %v", err)
	}
	if err := open(6); err != nil {
		t.Fatalf("6 (never seen, inside the window): %v", err)
	}
	// A forged frame neither passes nor moves the window.
	forged := append([]byte(nil), sealed[ReplayWindowSize+9]...)
	forged[len(forged)-1] ^= 1
	if _, err := rx.Open(forged); err == nil || errors.Is(err, ErrReplayed) {
		t.Fatalf("forged: %v", err)
	}
	if err := open(ReplayWindowSize + 9); err != nil {
		t.Fatalf("the real frame after a forged copy: %v", err)
	}
	if _, err := rx.Open(sealed[0][:27]); err != ErrFrameTooShort {
		t.Fatalf("short: %v", err)
	}
}

func TestSessionDropsReplayedFrames(t *testing.T) {
	for _, strict := range []bool{false, true} {
		p := newPipe(vCode, vCode, Options{StrictOrder: strict}, Options{StrictOrder: strict})
		_ = p.ini.Start()
		p.resp.SendFrame(obj("t", "wmsg", "id", "1", "s", "a"))
		replay := []byte(p.wire[len(p.wire)-1])
		p.resp.SendFrame(obj("t", "wmsg", "id", "1", "s", "b"))
		p.ini.OnMessage(replay, false)
		p.ini.OnMessage(replay, false)
		p.resp.SendFrame(obj("t", "wmsg", "id", "1", "s", "c"))
		var got []any
		for _, f := range p.iniFrames {
			got = append(got, f.Val("s"))
		}
		if len(p.iniErr) != 0 || !p.ini.IsReady() || len(got) != 3 || got[0] != "a" || got[1] != "b" || got[2] != "c" {
			t.Fatalf("strict=%v: frames %v errs %v", strict, got, p.iniErr)
		}
	}
}
