package herdr

// The relay's end-to-end encryption (shared/lib/relayE2E/crypto.ts,
// session.ts, frames.ts): one authenticated, forward-secret channel over a
// relay-bridged (or LAN-direct) WebSocket, so the relay only ever forwards
// ciphertext.
//
//	initiator (this desktop)                responder (the host)
//	── hi {epk_i, n_i, bin} ────────────────▶
//	◀──────────────── hi {epk_r, n_r, cr, bin}
//	verify cr (wrong code / MITM → abort)
//	── ok {ci} ──────────────────────────────▶
//	═══════════════ AEAD data frames ═══════════════
//
// The connect code salts every HKDF, so a relay without it cannot derive
// matching keys and the confirm tags fail.

import (
	"bytes"
	"compress/flate"
	"context"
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
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

const (
	rmtCompressMinBytes     = 1024
	rmtCompressMinSavings   = 64
	rmtMaxDecompressedFrame = 64 << 20
)

var (
	rmtJPEGPrefix = []byte(`{"type":"frame",`)
	rmtFlatePool  = sync.Pool{
		New: func() any {
			w, _ := flate.NewWriter(io.Discard, flate.BestSpeed)
			return w
		},
	}
	rmtFlateReaderPool = sync.Pool{
		New: func() any {
			return flate.NewReader(bytes.NewReader(nil))
		},
	}
	rmtFlateBufPool = sync.Pool{
		New: func() any { return new(bytes.Buffer) },
	}
	rmtEmptyFlateSrc = bytes.NewReader(nil)
)

func rmtDeflateRaw(src []byte) ([]byte, bool) {
	if len(src) < rmtCompressMinBytes || bytes.HasPrefix(src, rmtJPEGPrefix) {
		return nil, false
	}
	buf := rmtFlateBufPool.Get().(*bytes.Buffer)
	buf.Reset()
	w := rmtFlatePool.Get().(*flate.Writer)
	w.Reset(buf)
	_, err := w.Write(src)
	cerr := w.Close()
	rmtFlatePool.Put(w)
	if err != nil || cerr != nil || buf.Len()+rmtCompressMinSavings >= len(src) {
		if buf.Cap() <= 4<<20 {
			rmtFlateBufPool.Put(buf)
		}
		return nil, false
	}
	out := make([]byte, buf.Len())
	copy(out, buf.Bytes())
	if buf.Cap() <= 4<<20 {
		rmtFlateBufPool.Put(buf)
	}
	return out, true
}

func rmtInflateRaw(src []byte) ([]byte, error) {
	rc := rmtFlateReaderPool.Get().(io.ReadCloser)
	if err := rc.(flate.Resetter).Reset(bytes.NewReader(src), nil); err != nil {
		_ = rc.(flate.Resetter).Reset(rmtEmptyFlateSrc, nil)
		rmtFlateReaderPool.Put(rc)
		return nil, err
	}
	buf := rmtFlateBufPool.Get().(*bytes.Buffer)
	buf.Reset()
	_, err := buf.ReadFrom(io.LimitReader(rc, rmtMaxDecompressedFrame+1))
	_ = rc.Close()
	_ = rc.(flate.Resetter).Reset(rmtEmptyFlateSrc, nil)
	rmtFlateReaderPool.Put(rc)
	if err != nil {
		if buf.Cap() <= 4<<20 {
			rmtFlateBufPool.Put(buf)
		}
		return nil, err
	}
	if buf.Len() > rmtMaxDecompressedFrame {
		return nil, errors.New("E2E compressed frame exceeds size limit")
	}
	out := make([]byte, buf.Len())
	copy(out, buf.Bytes())
	if buf.Cap() <= 4<<20 {
		rmtFlateBufPool.Put(buf)
	}
	return out, nil
}

const rmtProtocol = "alma-relay-e2e/v1"

// RemotePairingReplaced is the `err` a host sends for a code it replaced.
const RemotePairingReplaced = "pairing-replaced"

// RemotePairingReplacedError is what the initiator fails with once that
// `err` checks out; the tunnel stops redialling on it.
const RemotePairingReplacedError = "This computer's pairing code was changed. Pair again."

const rmtAuthFailed = "Handshake authentication failed (wrong code or man-in-the-middle)"

func rmtB64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func rmtUnB64(s string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
}

// RemoteRoutingToken is deriveRoutingToken: the relay URL's path segment,
// derived one-way from the code.
func RemoteRoutingToken(code string) string {
	b, _ := hkdf.Key(sha256.New, []byte(code), []byte(rmtProtocol+"/routing"), "", 16)
	return rmtB64(b)
}

// rmtReplacedProof is pairingReplacedProof: only a holder of the code can
// tell an initiator to stop dialling, bound to its fresh nonce.
func rmtReplacedProof(code string, initiatorNonce []byte) []byte {
	m := hmac.New(sha256.New, []byte(code))
	m.Write([]byte("alma-pairing-replaced"))
	m.Write(initiatorNonce)
	return m.Sum(nil)
}

type rmtKeys struct {
	c2s, s2c, cr, ci []byte
}

// rmtDeriveKeys is deriveSessionKeys.
func rmtDeriveKeys(priv *ecdh.PrivateKey, peer []byte, code string, epkI, epkR, nI, nR []byte) (rmtKeys, error) {
	pub, err := ecdh.P256().NewPublicKey(peer)
	if err != nil {
		return rmtKeys{}, err
	}
	shared, err := priv.ECDH(pub)
	if err != nil {
		return rmtKeys{}, err
	}
	h := sha256.New()
	h.Write([]byte(rmtProtocol))
	h.Write(epkI)
	h.Write(epkR)
	h.Write(nI)
	h.Write(nR)
	transcript := string(h.Sum(nil))
	salt := []byte(code)
	var k rmtKeys
	for _, p := range []struct {
		dst  *[]byte
		info string
	}{{&k.c2s, "c2s|"}, {&k.s2c, "s2c|"}, {&k.cr, "confirm-r|"}, {&k.ci, "confirm-i|"}} {
		if *p.dst, err = hkdf.Key(sha256.New, shared, salt, p.info+transcript, 32); err != nil {
			return rmtKeys{}, err
		}
	}
	return k, nil
}

func rmtGCM(key []byte) cipher.AEAD {
	blk, _ := aes.NewCipher(key)
	g, _ := cipher.NewGCM(blk)
	return g
}

// rmtFrame is an inner frame; `b` is always []byte here.
type rmtFrame = map[string]any

// rmtSession is the established channel: AeadStream each way.
type rmtSession struct {
	binary   bool
	streamed bool
	windowed bool
	strict   bool
	compress bool
	// rtt runs from sending our hello to the peer's: one round trip to the host.
	rtt  time.Duration
	seal cipher.AEAD
	open cipher.AEAD
	mu   sync.Mutex
	ctr  uint64
	// win is the receive side's replay window; read from one goroutine.
	win rmtReplayWindow
}

// rmtReplayWindowSize is how far behind the newest accepted frame a late
// one may still arrive (a DTLS/IPsec-style sliding window, as in
// server-go/internal/relaye2e).
const rmtReplayWindowSize = 1024

// errRmtReplayed is a frame the replay window drops: its counter was
// accepted already or is a window behind. Not a session failure — that
// would hand the relay a kill switch — the frame is dropped and the read
// goes on. (yetone/alma-relay#2)
var errRmtReplayed = errors.New("E2E frame replayed or too old")

// rmtReplayWindow tracks which counters one receive direction accepted.
// Gaps (frames lost on the way) pass; repeats and frames that fell out of
// the window do not.
type rmtReplayWindow struct {
	// next is one past the newest accepted counter.
	next uint64
	// seen holds bit c%size for each accepted c in [next-size, next).
	seen [rmtReplayWindowSize / 64]uint64
}

func (w *rmtReplayWindow) fresh(c uint64) bool {
	if c >= w.next {
		return true
	}
	if w.next-c > rmtReplayWindowSize {
		return false
	}
	i := c % rmtReplayWindowSize
	return w.seen[i/64]&(1<<(i%64)) == 0
}

// accept records c, which passed fresh and authenticated.
func (w *rmtReplayWindow) accept(c uint64) {
	if c >= w.next {
		if c-w.next >= rmtReplayWindowSize {
			w.seen = [rmtReplayWindowSize / 64]uint64{}
		} else {
			for n := w.next; n < c; n++ {
				i := n % rmtReplayWindowSize
				w.seen[i/64] &^= 1 << (i % 64)
			}
		}
		w.next = c + 1
	}
	i := c % rmtReplayWindowSize
	w.seen[i/64] |= 1 << (i % 64)
}

func (s *rmtSession) sealFrame(f rmtFrame) []byte {
	pt := rmtEncodeFrameWith(f, s.binary, s.compress)
	s.mu.Lock()
	n := s.ctr
	s.ctr++
	s.mu.Unlock()
	nonce := make([]byte, 12, 12+len(pt)+16)
	binary.BigEndian.PutUint64(nonce[4:], n)
	return s.seal.Seal(nonce, nonce, pt, nil)
}

// openFrame decrypts one frame. A replay is errRmtReplayed, to drop;
// any other error fails the session. Call from one goroutine.
func (s *rmtSession) openFrame(data []byte) (rmtFrame, error) {
	if len(data) < 12+16 {
		return nil, errors.New("E2E frame too short")
	}
	c := binary.BigEndian.Uint64(data[4:12])
	if s.strict && c > s.win.next {
		return nil, fmt.Errorf("E2E frame out of order (expected #%d, got #%d)", s.win.next, c)
	}
	if !s.win.fresh(c) {
		return nil, errRmtReplayed
	}
	pt, err := s.open.Open(nil, data[:12], data[12:], nil)
	if err != nil {
		return nil, errors.New("E2E frame failed to decrypt")
	}
	s.win.accept(c)
	return rmtDecodeFrame(pt)
}

// rmtEncodeFrame is encodeInnerFrame: binary (0x00 | u32 headLen | header
// | payload) for bytes and wmsg text when the peer offered it, else JSON
// with `b` in base64url.
func rmtEncodeFrame(f rmtFrame, bin bool) []byte {
	return rmtEncodeFrameWith(f, bin, false)
}

func rmtEncodeFrameWith(f rmtFrame, bin, compress bool) []byte {
	b, hasB := f["b"].([]byte)
	if bin {
		field, payload := "", []byte(nil)
		compressed := false
		if hasB {
			field, payload = "b", b
		} else if s, ok := f["s"].(string); ok && f["t"] == "wmsg" {
			field, payload = "s", []byte(s)
			if compress {
				if packed, ok := rmtDeflateRaw(payload); ok {
					payload = packed
					compressed = true
				}
			}
		}
		if field != "" {
			head := make(rmtFrame, len(f)+2)
			for k, v := range f {
				if k != field {
					head[k] = v
				}
			}
			head["$"] = field
			if compressed {
				head["z"] = 1
			}
			hj, _ := json.Marshal(head)
			out := make([]byte, 5+len(hj)+len(payload))
			binary.BigEndian.PutUint32(out[1:5], uint32(len(hj)))
			copy(out[5:], hj)
			copy(out[5+len(hj):], payload)
			return out
		}
	}
	if hasB {
		g := make(rmtFrame, len(f))
		for k, v := range f {
			g[k] = v
		}
		g["b"] = rmtB64(b)
		f = g
	}
	j, _ := json.Marshal(f)
	return j
}

// rmtDecodeFrame is decodeInnerFrame; it accepts both forms.
func rmtDecodeFrame(pt []byte) (rmtFrame, error) {
	if len(pt) > 0 && pt[0] == 0 {
		if len(pt) < 5 {
			return nil, errors.New("E2E frame header truncated")
		}
		n := int(binary.BigEndian.Uint32(pt[1:5]))
		if n < 0 || 5+n > len(pt) {
			return nil, errors.New("E2E frame header truncated")
		}
		var f rmtFrame
		if err := json.Unmarshal(pt[5:5+n], &f); err != nil {
			return nil, err
		}
		field := f["$"]
		delete(f, "$")
		compressed := rmtNum(f["z"]) == 1
		delete(f, "z")
		payload := pt[5+n:]
		if compressed {
			inflated, err := rmtInflateRaw(payload)
			if err != nil {
				return nil, err
			}
			payload = inflated
		}
		if field == "s" {
			f["s"] = string(payload)
		} else {
			f["b"] = payload
		}
		return f, nil
	}
	var f rmtFrame
	if err := json.Unmarshal(pt, &f); err != nil {
		return nil, err
	}
	if s, ok := f["b"].(string); ok {
		b, err := rmtUnB64(s)
		if err != nil {
			return nil, err
		}
		f["b"] = b
	}
	return f, nil
}

// rmtConn is the socket a session runs over (*websocket.Conn).
type rmtConn interface {
	Read(ctx context.Context) (websocket.MessageType, []byte, error)
	Write(ctx context.Context, typ websocket.MessageType, p []byte) error
}

type rmtHello struct {
	T       string `json:"t"`
	EPK     string `json:"epk,omitempty"`
	N       string `json:"n,omitempty"`
	CR      string `json:"cr,omitempty"`
	CI      string `json:"ci,omitempty"`
	Bin     int    `json:"bin,omitempty"`
	SB      int    `json:"sb,omitempty"`
	RW      int    `json:"rw,omitempty"`
	SO      int    `json:"so,omitempty"`
	GZ      int    `json:"gz,omitempty"`
	Message string `json:"message,omitempty"`
	Proof   string `json:"proof,omitempty"`
}

func rmtWriteJSON(ctx context.Context, c rmtConn, v any) error {
	b, _ := json.Marshal(v)
	return c.Write(ctx, websocket.MessageText, b)
}

// rmtReadHello reads the next handshake text frame (binary data before
// ready is stray and skipped, as the session does).
func rmtReadHello(ctx context.Context, c rmtConn) (rmtHello, error) {
	for {
		typ, data, err := c.Read(ctx)
		if err != nil {
			return rmtHello{}, err
		}
		if typ != websocket.MessageText {
			continue
		}
		var h rmtHello
		if err := json.Unmarshal(data, &h); err != nil {
			return rmtHello{}, err
		}
		return h, nil
	}
}

// rmtInitiate runs the initiator's handshake (E2ESession, role
// initiator, binary frames offered).
func rmtInitiate(ctx context.Context, c rmtConn, code string) (*rmtSession, error) {
	priv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	epk := priv.PublicKey().Bytes()
	nonce := make([]byte, 16)
	_, _ = rand.Read(nonce)
	offerGZ := 1
	if os.Getenv("ALMA_NO_RELAY_WS_COMPRESS") == "1" {
		offerGZ = 0
	}
	if err := rmtWriteJSON(ctx, c, rmtHello{T: "hi", EPK: rmtB64(epk), N: rmtB64(nonce), Bin: 1, SB: 1, RW: 1, SO: 1, GZ: offerGZ}); err != nil {
		return nil, err
	}
	helloSent := time.Now()
	for {
		h, err := rmtReadHello(ctx, c)
		if err != nil {
			return nil, err
		}
		switch h.T {
		case "hi":
			rtt := time.Since(helloSent)
			peer, err1 := rmtUnB64(h.EPK)
			nR, err2 := rmtUnB64(h.N)
			cr, err3 := rmtUnB64(h.CR)
			if err := errors.Join(err1, err2, err3); err != nil {
				return nil, err
			}
			k, err := rmtDeriveKeys(priv, peer, code, epk, peer, nonce, nR)
			if err != nil {
				return nil, err
			}
			if subtle.ConstantTimeCompare(cr, k.cr) != 1 {
				_ = rmtWriteJSON(ctx, c, rmtHello{T: "err", Message: "auth-failed"})
				return nil, errors.New(rmtAuthFailed)
			}
			if err := rmtWriteJSON(ctx, c, rmtHello{T: "ok", CI: rmtB64(k.ci)}); err != nil {
				return nil, err
			}
			// The initiator sends with c2s and receives with s2c.
			return &rmtSession{
				binary:   h.Bin == 1,
				streamed: h.SB == 1,
				windowed: h.RW == 1,
				strict:   h.SO == 1,
				compress: h.Bin == 1 && offerGZ == 1 && h.GZ == 1,
				rtt:      rtt,
				seal:     rmtGCM(k.c2s),
				open:     rmtGCM(k.s2c),
			}, nil
		case "err":
			if h.Message == RemotePairingReplaced && h.Proof != "" {
				if p, err := rmtUnB64(h.Proof); err == nil && hmac.Equal(p, rmtReplacedProof(code, nonce)) {
					return nil, errors.New(RemotePairingReplacedError)
				}
			}
			msg := h.Message
			if msg == "" {
				msg = "unknown"
			}
			return nil, fmt.Errorf("Peer rejected handshake: %s", msg)
		}
	}
}

// rmtRespond is the responder's handshake (the host's side). The app
// never answers; the tests' fake host does.
func rmtRespond(ctx context.Context, c rmtConn, code string, retired bool) (*rmtSession, error) {
	return rmtRespondOpts(ctx, c, code, retired, false)
}

func rmtRespondOpts(ctx context.Context, c rmtConn, code string, retired, allowStreamed bool) (*rmtSession, error) {
	hi, err := rmtReadHello(ctx, c)
	if err != nil {
		return nil, err
	}
	if hi.T != "hi" {
		return nil, errors.New("expected hi")
	}
	nI, err := rmtUnB64(hi.N)
	if err != nil {
		return nil, err
	}
	if retired {
		_ = rmtWriteJSON(ctx, c, rmtHello{T: "err", Message: RemotePairingReplaced, Proof: rmtB64(rmtReplacedProof(code, nI))})
		return nil, errors.New(RemotePairingReplaced)
	}
	peer, err := rmtUnB64(hi.EPK)
	if err != nil {
		return nil, err
	}
	priv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	epk := priv.PublicKey().Bytes()
	nR := make([]byte, 16)
	_, _ = rand.Read(nR)
	k, err := rmtDeriveKeys(priv, peer, code, peer, epk, nI, nR)
	if err != nil {
		return nil, err
	}
	bin, sb, rw, so, gz := 0, 0, 0, 0, 0
	if hi.Bin == 1 {
		bin = 1
	}
	if allowStreamed && hi.SB == 1 {
		sb = 1
	}
	if hi.RW == 1 {
		rw = 1
	}
	if hi.SO == 1 {
		so = 1
	}
	if bin == 1 && hi.GZ == 1 && os.Getenv("ALMA_NO_RELAY_WS_COMPRESS") != "1" {
		gz = 1
	}
	if err := rmtWriteJSON(ctx, c, rmtHello{T: "hi", EPK: rmtB64(epk), N: rmtB64(nR), CR: rmtB64(k.cr), Bin: bin, SB: sb, RW: rw, SO: so, GZ: gz}); err != nil {
		return nil, err
	}
	ok, err := rmtReadHello(ctx, c)
	if err != nil {
		return nil, err
	}
	ci, _ := rmtUnB64(ok.CI)
	if ok.T != "ok" || !bytes.Equal(ci, k.ci) {
		return nil, errors.New(rmtAuthFailed)
	}
	return &rmtSession{
		binary:   bin == 1,
		streamed: sb == 1,
		windowed: rw == 1,
		strict:   so == 1,
		compress: gz == 1,
		seal:     rmtGCM(k.s2c),
		open:     rmtGCM(k.c2s),
	}, nil
}
