package relaye2e

import (
	"crypto/ecdh"
	"encoding/binary"
	"errors"
	"log"
	"sync"
	"sync/atomic"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// PairingReplaced is the `err` message a desktop sends for a code it has
// replaced (with a proof, see PairingReplacedProof).
const PairingReplaced = "pairing-replaced"

// PairingReplacedError is what the initiator fails with once that `err`
// checks out.
const PairingReplacedError = "This computer's pairing code was changed. Pair again."

const authFailed = "Handshake authentication failed (wrong code or man-in-the-middle)"

// Role is the side of the handshake.
type Role int

const (
	Initiator Role = iota // the phone
	Responder             // the desktop
)

// Options configure a Session (E2ESessionOptions).
type Options struct {
	Role Role
	Code string
	// Send carries handshake JSON (text) or sealed frames (binary).
	Send    func(data []byte, text bool)
	OnReady func()
	// OnFrame gets each decrypted inner frame, `b` as []byte. It runs on
	// the caller of OnMessage and must not block.
	OnFrame func(*jsonx.Object)
	OnError func(string)
	// NoBinaryFrames turns off offering/accepting binary inner frames.
	NoBinaryFrames bool
	// StreamedBodies / ResponseWindow: the caller speaks them.
	StreamedBodies bool
	ResponseWindow bool
	// StrictOrder: offer/accept StrictOrderField.
	StrictOrder bool
	// CompressFrames: offer/accept CompressFramesField (raw deflate on binary wmsg text).
	CompressFrames bool
	// Retired (responder): answer every hi with a signed PairingReplaced.
	Retired bool
}

type sessionState int

const (
	stInit sessionState = iota
	stAwaitHi
	stAwaitOk
	stReady
	stFailed
)

// Session is E2ESession: the handshake and the AEAD framing, either role.
// SendFrame is safe from any goroutine; frames go out in call order.
// OnMessage must be called from one goroutine at a time, in arrival order.
type Session struct {
	o Options

	mu       sync.Mutex // state and the outgoing path (seal + Send in order)
	state    sessionState
	eph      *ecdh.PrivateKey
	myNonce  []byte
	keys     *SessionKeys
	sendS    *AeadStream
	recvS    *AeadStream
	outbox   []*jsonx.Object
	bin      bool
	streamed bool
	windowed bool
	strict   bool
	// replays counts frames the replay window dropped (logged at 1, 2, 4…).
	replays  atomic.Uint64
	compress bool
}

// NewSession makes a session; an initiator then calls Start.
func NewSession(o Options) *Session {
	return &Session{o: o, myNonce: RandomNonce16()}
}

func (s *Session) offerBinary() bool { return !s.o.NoBinaryFrames }

// Start sends the initiator's hi.
func (s *Session) Start() error {
	if s.o.Role != Initiator {
		return nil
	}
	k, err := GenerateKey()
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.eph = k
	s.state = stAwaitHi
	hi := jsonx.NewObject()
	hi.Set("t", "hi")
	hi.Set("epk", B64uEncode(k.PublicKey().Bytes()))
	hi.Set("n", B64uEncode(s.myNonce))
	if s.offerBinary() {
		hi.Set(BinaryFramesField, 1.0)
	}
	if s.o.StreamedBodies {
		hi.Set(StreamedBodiesField, 1.0)
	}
	if s.o.ResponseWindow {
		hi.Set(ResponseWindowField, 1.0)
	}
	if s.o.StrictOrder {
		hi.Set(StrictOrderField, 1.0)
	}
	if s.offerBinary() && s.o.CompressFrames {
		hi.Set(CompressFramesField, 1.0)
	}
	s.mu.Unlock()
	s.o.Send(jsonx.Marshal(hi), true)
	return nil
}

// IsReady reports a finished handshake.
func (s *Session) IsReady() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.state == stReady }

// UsesBinaryFrames: both peers offered binary inner frames.
func (s *Session) UsesBinaryFrames() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.bin }

// UsesStreamedBodies: both peers offered streamed bodies.
func (s *Session) UsesStreamedBodies() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.streamed }

// UsesResponseWindow: both peers offered the response window.
func (s *Session) UsesResponseWindow() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.windowed }

// UsesStrictOrder: both peers offered StrictOrderField.
func (s *Session) UsesStrictOrder() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.strict }

// UsesCompression: both peers offered CompressFramesField alongside binary frames.
func (s *Session) UsesCompression() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.compress }

// SendFrame queues (before the handshake) or seals and sends an inner frame.
func (s *Session) SendFrame(frame *jsonx.Object) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sendLocked(frame)
}

func (s *Session) sendLocked(frame *jsonx.Object) {
	switch {
	case s.state == stFailed:
	case s.state != stReady || s.sendS == nil:
		s.outbox = append(s.outbox, frame)
	default:
		s.o.Send(s.sendS.Seal(EncodeInnerFrameWith(frame, s.bin, s.compress)), false)
	}
}

// OnMessage handles one message from the peer: handshake JSON (text) or a
// sealed frame (binary).
func (s *Session) OnMessage(data []byte, text bool) {
	s.mu.Lock()
	if s.state == stFailed {
		s.mu.Unlock()
		return
	}
	if text {
		s.mu.Unlock()
		v, err := jsonx.Parse([]byte(textDecode(data)))
		if err != nil {
			s.fail(err.Error())
			return
		}
		if v == nil {
			s.fail("Cannot read properties of null (reading 't')")
			return
		}
		msg, ok := jsonx.AsObject(v)
		if !ok {
			msg = jsonx.NewObject()
		}
		s.onHandshake(msg)
		return
	}
	recv, strict := s.recvS, s.strict
	s.mu.Unlock()
	if recv == nil {
		return // stray data before ready
	}
	open := recv.Open
	if strict {
		open = recv.OpenInOrder
	}
	plain, err := open(data)
	if errors.Is(err, ErrReplayed) {
		// A repeat (or a frame older than the window) from the relay: drop
		// it, keep the session.
		if n := s.replays.Add(1); n&(n-1) == 0 {
			log.Printf("[relay-e2e] dropped a replayed or too-old frame #%d (%d so far)", frameCounter(data), n)
		}
		return
	}
	if err != nil {
		s.fail(err.Error())
		return
	}
	frame, err := DecodeInnerFrame(plain)
	if err != nil {
		s.fail(err.Error())
		return
	}
	if s.o.OnFrame != nil {
		s.o.OnFrame(frame)
	}
}

// frameCounter is the counter in a sealed frame's nonce (callers checked
// its length).
func frameCounter(frame []byte) uint64 { return binary.BigEndian.Uint64(frame[4:12]) }

func str(v any) string { return jsonx.ToString(v) }

func (s *Session) onHandshake(msg *jsonx.Object) {
	t := msg.Val("t")
	s.mu.Lock()
	state := s.state
	s.mu.Unlock()
	switch {
	case s.o.Role == Responder && t == "hi" && state == stInit && s.o.Retired:
		n, err := B64uDecode(str(msg.Val("n")))
		if err != nil {
			s.fail(err.Error())
			return
		}
		e := jsonx.NewObject()
		e.Set("t", "err")
		e.Set("message", PairingReplaced)
		e.Set("proof", PairingReplacedProof(s.o.Code, n))
		s.o.Send(jsonx.Marshal(e), true)
		s.fail(PairingReplaced)

	case s.o.Role == Responder && t == "hi" && state == stInit:
		peerPub, err1 := B64uDecode(str(msg.Val("epk")))
		peerNonce, err2 := B64uDecode(str(msg.Val("n")))
		if err := errors.Join(err1, err2); err != nil {
			s.fail(err.Error())
			return
		}
		k, err := GenerateKey()
		if err != nil {
			s.fail(err.Error())
			return
		}
		keys, err := DeriveSessionKeys(DeriveParams{
			Private: k, PeerPublicRaw: peerPub, Code: s.o.Code,
			InitiatorPublicRaw: peerPub, ResponderPublicRaw: k.PublicKey().Bytes(),
			InitiatorNonce: peerNonce, ResponderNonce: s.myNonce,
		})
		if err != nil {
			s.fail(err.Error())
			return
		}
		s.mu.Lock()
		s.bin = s.offerBinary() && msg.Val(BinaryFramesField) == 1.0
		s.streamed = s.o.StreamedBodies && msg.Val(StreamedBodiesField) == 1.0
		s.windowed = s.o.ResponseWindow && msg.Val(ResponseWindowField) == 1.0
		s.strict = s.o.StrictOrder && msg.Val(StrictOrderField) == 1.0
		s.compress = s.bin && s.o.CompressFrames && msg.Val(CompressFramesField) == 1.0
		s.eph, s.keys, s.state = k, keys, stAwaitOk
		hi := jsonx.NewObject()
		hi.Set("t", "hi")
		hi.Set("epk", B64uEncode(k.PublicKey().Bytes()))
		hi.Set("n", B64uEncode(s.myNonce))
		hi.Set("cr", B64uEncode(keys.ConfirmResponder))
		if s.bin {
			hi.Set(BinaryFramesField, 1.0)
		}
		if s.streamed {
			hi.Set(StreamedBodiesField, 1.0)
		}
		if s.windowed {
			hi.Set(ResponseWindowField, 1.0)
		}
		if s.strict {
			hi.Set(StrictOrderField, 1.0)
		}
		if s.compress {
			hi.Set(CompressFramesField, 1.0)
		}
		s.mu.Unlock()
		s.o.Send(jsonx.Marshal(hi), true)

	case s.o.Role == Initiator && t == "hi" && state == stAwaitHi:
		peerPub, err1 := B64uDecode(str(msg.Val("epk")))
		peerNonce, err2 := B64uDecode(str(msg.Val("n")))
		if err := errors.Join(err1, err2); err != nil {
			s.fail(err.Error())
			return
		}
		keys, err := DeriveSessionKeys(DeriveParams{
			Private: s.eph, PeerPublicRaw: peerPub, Code: s.o.Code,
			InitiatorPublicRaw: s.eph.PublicKey().Bytes(), ResponderPublicRaw: peerPub,
			InitiatorNonce: s.myNonce, ResponderNonce: peerNonce,
		})
		if err != nil {
			s.fail(err.Error())
			return
		}
		cr, _ := B64uDecode(str(msg.Val("cr")))
		if !TimingSafeEqual(cr, keys.ConfirmResponder) {
			s.fail(authFailed)
			e := jsonx.NewObject()
			e.Set("t", "err")
			e.Set("message", "auth-failed")
			s.o.Send(jsonx.Marshal(e), true)
			return
		}
		ok := jsonx.NewObject()
		ok.Set("t", "ok")
		ok.Set("ci", B64uEncode(keys.ConfirmInitiator))
		s.mu.Lock()
		s.bin = s.offerBinary() && msg.Val(BinaryFramesField) == 1.0
		s.streamed = s.o.StreamedBodies && msg.Val(StreamedBodiesField) == 1.0
		s.windowed = s.o.ResponseWindow && msg.Val(ResponseWindowField) == 1.0
		s.strict = s.o.StrictOrder && msg.Val(StrictOrderField) == 1.0
		s.compress = s.bin && s.o.CompressFrames && msg.Val(CompressFramesField) == 1.0
		s.keys = keys
		s.mu.Unlock()
		s.o.Send(jsonx.Marshal(ok), true)
		s.markReady(keys.C2S, keys.S2C) // initiator: sends c2s, receives s2c

	case s.o.Role == Responder && t == "ok" && state == stAwaitOk:
		ci, _ := B64uDecode(str(msg.Val("ci")))
		s.mu.Lock()
		keys := s.keys
		s.mu.Unlock()
		if !TimingSafeEqual(ci, keys.ConfirmInitiator) {
			s.fail(authFailed)
			return
		}
		s.markReady(keys.S2C, keys.C2S) // responder: sends s2c, receives c2s

	case t == "err":
		if s.o.Role == Initiator && msg.Val("message") == PairingReplaced {
			if proof, ok := msg.Val("proof").(string); ok {
				got, _ := B64uDecode(proof)
				want, _ := B64uDecode(PairingReplacedProof(s.o.Code, s.myNonce))
				if TimingSafeEqual(got, want) {
					s.fail(PairingReplacedError)
					return
				}
			}
		}
		m := "unknown"
		if jsonx.Truthy(msg.Val("message")) {
			m = str(msg.Val("message"))
		}
		s.fail("Peer rejected handshake: " + m)
	}
}

func (s *Session) markReady(sendKey, recvKey []byte) {
	snd, err1 := NewAeadStream(sendKey)
	rcv, err2 := NewAeadStream(recvKey)
	if err := errors.Join(err1, err2); err != nil {
		s.fail(err.Error())
		return
	}
	// Ready and the queued frames flushed under one lock, so a frame sent
	// meanwhile from another goroutine cannot overtake them.
	s.mu.Lock()
	s.sendS, s.recvS, s.state = snd, rcv, stReady
	queued := s.outbox
	s.outbox = nil
	for _, f := range queued {
		s.sendLocked(f)
	}
	s.mu.Unlock()
	if s.o.OnReady != nil {
		s.o.OnReady()
	}
}

func (s *Session) fail(message string) {
	s.mu.Lock()
	if s.state == stFailed {
		s.mu.Unlock()
		return
	}
	s.state = stFailed
	s.mu.Unlock()
	if s.o.OnError != nil {
		s.o.OnError(message)
	}
}
