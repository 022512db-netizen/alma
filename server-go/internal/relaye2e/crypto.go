// Package relaye2e is the Go port of src/lib/relayE2E: the end-to-end
// encrypted channel the phone and the desktop speak inside the relay's
// "__alma_e2e__" socket. The relay only ever sees ciphertext.
//
// Handshake (one relay-bridged WebSocket):
//
//	initiator (phone)                       responder (desktop)
//	── hi {epk_i, n_i} ───────────────────▶
//	                                 generate epk_r; dh = ECDH(sk_r, epk_i)
//	                                 keys = KDF(dh, code, transcript)
//	◀───────────── hi {epk_r, n_r, cr} ───   cr = confirm tag (proves keys)
//	── ok {ci} ───────────────────────────▶  verify ci
//	═══════════════ AEAD data frames ═══════════════
//
// The bytes on the wire are the same as the TypeScript version's: the
// phone apps and the TS code interoperate with this one unchanged.
package relaye2e

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
)

// Protocol is the transcript label.
const Protocol = "alma-relay-e2e/v1"

// B64uEncode is base64url without padding.
func B64uEncode(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// B64uDecode accepts base64url or base64, padded or not (atob after the
// TS version's character swap).
func B64uDecode(s string) ([]byte, error) {
	s = strings.NewReplacer("-", "+", "_", "/").Replace(s)
	s = strings.TrimRight(s, "=")
	return base64.RawStdEncoding.DecodeString(s)
}

// TimingSafeEqual compares in constant time; lengths must match.
func TimingSafeEqual(a, b []byte) bool {
	return len(a) == len(b) && subtle.ConstantTimeCompare(a, b) == 1
}

// DeriveRoutingToken is the relay routing token in place of the code:
// HKDF-SHA256(ikm=code, salt="alma-relay-e2e/v1/routing", info="", 128 bits).
func DeriveRoutingToken(code string) string {
	k, err := hkdf.Key(sha256.New, []byte(code), []byte(Protocol+"/routing"), "", 16)
	if err != nil {
		panic(err) // fixed sizes: cannot fail
	}
	return B64uEncode(k)
}

// PairingReplacedProof is HMAC-SHA256(code, "alma-pairing-replaced" ‖ n_i).
func PairingReplacedProof(code string, initiatorNonce []byte) string {
	m := hmac.New(sha256.New, []byte(code))
	m.Write([]byte("alma-pairing-replaced"))
	m.Write(initiatorNonce)
	return B64uEncode(m.Sum(nil))
}

// GenerateKey makes an ephemeral P-256 key.
func GenerateKey() (*ecdh.PrivateKey, error) { return ecdh.P256().GenerateKey(rand.Reader) }

// RandomNonce16 is a fresh 16-byte nonce.
func RandomNonce16() []byte {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return b
}

// SessionKeys are the per-direction AES keys and the confirm tags.
type SessionKeys struct {
	C2S, S2C                           []byte
	ConfirmResponder, ConfirmInitiator []byte
}

// DeriveParams are deriveSessionKeys' inputs.
type DeriveParams struct {
	Private                                *ecdh.PrivateKey
	PeerPublicRaw                          []byte
	Code                                   string
	InitiatorPublicRaw, ResponderPublicRaw []byte
	InitiatorNonce, ResponderNonce         []byte
}

// DeriveSessionKeys derives the keys from the ECDH secret, the code (the
// HKDF salt: it authenticates the handshake) and the transcript.
func DeriveSessionKeys(p DeriveParams) (*SessionKeys, error) {
	peer, err := ecdh.P256().NewPublicKey(p.PeerPublicRaw)
	if err != nil {
		return nil, err
	}
	shared, err := p.Private.ECDH(peer)
	if err != nil {
		return nil, err
	}
	h := sha256.New()
	h.Write([]byte(Protocol))
	h.Write(p.InitiatorPublicRaw)
	h.Write(p.ResponderPublicRaw)
	h.Write(p.InitiatorNonce)
	h.Write(p.ResponderNonce)
	transcript := h.Sum(nil)
	salt := []byte(p.Code)
	derive := func(label string) []byte {
		k, err := hkdf.Key(sha256.New, shared, salt, label+string(transcript), 32)
		if err != nil {
			panic(err)
		}
		return k
	}
	return &SessionKeys{
		C2S:              derive("c2s|"),
		S2C:              derive("s2c|"),
		ConfirmResponder: derive("confirm-r|"),
		ConfirmInitiator: derive("confirm-i|"),
	}, nil
}

// ReplayWindowSize is how far behind the newest accepted frame a late one
// may still arrive (a DTLS/IPsec-style sliding window). Senders number
// frames 0, 1, 2… per direction; a frame whose number was already accepted,
// or is older than the window, is a replay and is dropped.
const ReplayWindowSize = 1024

// ErrReplayed is a frame dropped by the replay window: already accepted or
// too old. It is not a session failure — failing the session on it would
// hand the relay a kill switch — so callers drop the frame and go on.
var ErrReplayed = errors.New("E2E frame replayed or too old")

// replayWindow tracks which counters one receive direction accepted.
// Gaps (frames lost on the way) are let through; only repeats and frames
// that fell out of the window are refused.
type replayWindow struct {
	// next is one past the newest accepted counter.
	next uint64
	// seen holds bit c%ReplayWindowSize for each accepted c in
	// [next-ReplayWindowSize, next).
	seen [ReplayWindowSize / 64]uint64
}

func (w *replayWindow) fresh(c uint64) bool {
	if c >= w.next {
		return true
	}
	if w.next-c > ReplayWindowSize {
		return false
	}
	i := c % ReplayWindowSize
	return w.seen[i/64]&(1<<(i%64)) == 0
}

// accept records c, which must have passed fresh and authenticated.
func (w *replayWindow) accept(c uint64) {
	if c >= w.next {
		if c-w.next >= ReplayWindowSize {
			w.seen = [ReplayWindowSize / 64]uint64{}
		} else {
			// Slots of the counters skipped over now stand for them, not
			// for the ones a window ago.
			for n := w.next; n < c; n++ {
				i := n % ReplayWindowSize
				w.seen[i/64] &^= 1 << (i % 64)
			}
		}
		w.next = c + 1
	}
	i := c % ReplayWindowSize
	w.seen[i/64] |= 1 << (i % 64)
}

// AeadStream is one direction: AES-256-GCM with a counter nonce (4 zero
// bytes, then the counter as a big-endian u64), sent ahead of the
// ciphertext. The receiving side keeps a replay window, so a stream is
// fresh per handshake (new keys, new window).
type AeadStream struct {
	aead    cipher.AEAD
	counter uint64
	win     replayWindow
}

// NewAeadStream keys one direction.
func NewAeadStream(key []byte) (*AeadStream, error) {
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(b)
	if err != nil {
		return nil, err
	}
	return &AeadStream{aead: g}, nil
}

// Seal encrypts one frame. Not safe for concurrent use: the caller sends
// frames in the order they were sealed.
func (s *AeadStream) Seal(plain []byte) []byte {
	nonce := make([]byte, 12, 12+len(plain)+16)
	binary.BigEndian.PutUint64(nonce[4:], s.counter)
	s.counter++
	return s.aead.Seal(nonce, nonce, plain, nil)
}

// ErrFrameTooShort mirrors the TS error text.
var ErrFrameTooShort = errors.New("E2E frame too short")

// frameMin is nonce(12) + GCM tag(16).
const frameMin = 12 + 16

// OpenInOrder is Open that also requires the frames numbered 0, 1, 2… with
// none missing: a frame lost on the way fails the next one. A frame from
// before the expected one is a replay: ErrReplayed, as with Open.
func (s *AeadStream) OpenInOrder(frame []byte) ([]byte, error) {
	if len(frame) < frameMin {
		return nil, ErrFrameTooShort
	}
	if got := binary.BigEndian.Uint64(frame[4:12]); got > s.win.next {
		return nil, fmt.Errorf("E2E frame out of order (expected #%d, got #%d)", s.win.next, got)
	}
	return s.Open(frame)
}

// Open decrypts one frame (the nonce comes with it). A frame the replay
// window refuses is ErrReplayed and is not decrypted. Not safe for
// concurrent use.
func (s *AeadStream) Open(frame []byte) ([]byte, error) {
	if len(frame) < frameMin {
		return nil, ErrFrameTooShort
	}
	c := binary.BigEndian.Uint64(frame[4:12])
	if !s.win.fresh(c) {
		return nil, ErrReplayed
	}
	pt, err := s.aead.Open(nil, frame[:12], frame[12:], nil)
	if err != nil {
		// WebCrypto's OperationError message.
		return nil, errors.New("The operation failed for an operation-specific reason")
	}
	s.win.accept(c)
	return pt, nil
}
