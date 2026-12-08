package relaye2e

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"errors"
	"io"
	"sync"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// Handshake `hi` fields (see shared/lib/relayE2E/frames.ts).
const (
	BinaryFramesField   = "bin" // binary inner frames
	StreamedBodiesField = "sb"  // streamed request bodies (hbody/hreqend/hack)
	ResponseWindowField = "rw"  // the initiator acknowledges hchunk bytes (hrack)
	// StrictOrderField: each side checks that sealed frames arrive numbered
	// 0, 1, 2…, so a frame lost on the way (a relay link that dropped and
	// resumed) fails the tunnel instead of going unnoticed. The desktop
	// resumes only such tunnels, and the phone answers its `sync`.
	StrictOrderField = "so"
	// CompressFramesField: raw RFC 1951 deflate on binary `wmsg` text payloads
	// (`"$": "s"`, `"z": 1` in header JSON) when both peers offer it alongside
	// `bin: 1`. Shrinks large JSON snapshots (/ws/herdr snapshot, file_tree_sync,
	// /ws/herdr/chat items, /ws/screen windows) 4x-14x over slow relays.
	CompressFramesField = "gz"
)

const (
	marker               = 0x00
	compressMinBytes     = 1024
	compressMinSavings   = 64
	maxDecompressedFrame = 64 << 20
)

var (
	// ErrFrameTooLarge guards DecodeInnerFrame against decompression bombs.
	ErrFrameTooLarge = errors.New("E2E compressed frame exceeds size limit")

	jpegFramePrefix = []byte(`{"type":"frame",`)

	flateWriterPool = sync.Pool{
		New: func() any {
			w, _ := flate.NewWriter(io.Discard, flate.BestSpeed)
			return w
		},
	}
	flateReaderPool = sync.Pool{
		New: func() any {
			return flate.NewReader(bytes.NewReader(nil))
		},
	}
	flateBufPool = sync.Pool{
		New: func() any { return new(bytes.Buffer) },
	}
	emptyFlateSrc = bytes.NewReader(nil)
)

// deflateRaw compresses src using pooled BestSpeed RFC 1951 raw deflate.
// Returns (compressed, true) only when strictly smaller by compressMinSavings.
func deflateRaw(src []byte) ([]byte, bool) {
	if len(src) < compressMinBytes || bytes.HasPrefix(src, jpegFramePrefix) {
		return nil, false
	}
	buf := flateBufPool.Get().(*bytes.Buffer)
	buf.Reset()
	w := flateWriterPool.Get().(*flate.Writer)
	w.Reset(buf)
	_, err := w.Write(src)
	cerr := w.Close()
	flateWriterPool.Put(w)
	if err != nil || cerr != nil || buf.Len()+compressMinSavings >= len(src) {
		if buf.Cap() <= 4<<20 {
			flateBufPool.Put(buf)
		}
		return nil, false
	}
	out := make([]byte, buf.Len())
	copy(out, buf.Bytes())
	if buf.Cap() <= 4<<20 {
		flateBufPool.Put(buf)
	}
	return out, true
}

func inflateRaw(src []byte) ([]byte, error) {
	rc := flateReaderPool.Get().(io.ReadCloser)
	if err := rc.(flate.Resetter).Reset(bytes.NewReader(src), nil); err != nil {
		_ = rc.(flate.Resetter).Reset(emptyFlateSrc, nil)
		flateReaderPool.Put(rc)
		return nil, err
	}
	buf := flateBufPool.Get().(*bytes.Buffer)
	buf.Reset()
	_, err := buf.ReadFrom(io.LimitReader(rc, maxDecompressedFrame+1))
	_ = rc.Close()
	_ = rc.(flate.Resetter).Reset(emptyFlateSrc, nil)
	flateReaderPool.Put(rc)
	if err != nil {
		if buf.Cap() <= 4<<20 {
			flateBufPool.Put(buf)
		}
		return nil, err
	}
	if buf.Len() > maxDecompressedFrame {
		return nil, ErrFrameTooLarge
	}
	out := make([]byte, buf.Len())
	copy(out, buf.Bytes())
	if buf.Cap() <= 4<<20 {
		flateBufPool.Put(buf)
	}
	return out, nil
}

// Frame bytes travel in `b` as []byte; everything else is plain jsonx.

// EncodeInnerFrame is encodeInnerFrame: JSON with `b` as base64url, or,
// when binary was agreed, 0x00 | u32 BE headLen | header JSON | payload
// with the header naming the payload field in `$`.
func EncodeInnerFrame(frame *jsonx.Object, bin bool) []byte {
	return EncodeInnerFrameWith(frame, bin, false)
}

// EncodeInnerFrameWith is EncodeInnerFrame with optional raw-deflate
// compression (`"z": 1`) for binary `wmsg` UTF-8 text payloads.
func EncodeInnerFrameWith(frame *jsonx.Object, bin, compress bool) []byte {
	bs, hasBytes := frame.Val("b").([]byte)
	if bin {
		field := ""
		var payload []byte
		compressed := false
		if hasBytes {
			field, payload = "b", bs
		} else if s, ok := frame.Val("s").(string); ok && frame.Val("t") == "wmsg" {
			field, payload = "s", utf8Bytes(s)
			if compress {
				if packed, ok := deflateRaw(payload); ok {
					payload = packed
					compressed = true
				}
			}
		}
		if field != "" {
			header := frame.Clone()
			header.Set("$", field)
			header.Delete(field)
			if compressed {
				header.Set("z", 1.0)
			}
			head := jsonx.Marshal(header)
			out := make([]byte, 5, 5+len(head)+len(payload))
			out[0] = marker
			binary.BigEndian.PutUint32(out[1:], uint32(len(head)))
			out = append(out, head...)
			return append(out, payload...)
		}
	}
	if hasBytes {
		c := frame.Clone()
		c.Set("b", B64uEncode(bs))
		return jsonx.Marshal(c)
	}
	return jsonx.Marshal(frame)
}

// utf8Bytes is TextEncoder.encode: invalid UTF-8 (a Go string from bytes)
// becomes U+FFFD. Valid UTF-8 (virtually all frames) skips two extra copies.
func utf8Bytes(s string) []byte {
	if utf8.ValidString(s) {
		return []byte(s)
	}
	return []byte(jsonx.DecodeUTF8([]byte(s)))
}

// ErrHeaderTruncated mirrors the TS error text.
var ErrHeaderTruncated = errors.New("E2E frame header truncated")

var bom = []byte{0xEF, 0xBB, 0xBF}

// textDecode is TextDecoder().decode: replacement characters, BOM dropped.
func textDecode(b []byte) string { return jsonx.DecodeUTF8(bytes.TrimPrefix(b, bom)) }

// DecodeInnerFrame is decodeInnerFrame. A JSON value that is not an object
// comes back as an empty object (no `t`: callers ignore it, as Node's
// switch did).
func DecodeInnerFrame(plain []byte) (*jsonx.Object, error) {
	if len(plain) > 0 && plain[0] == marker {
		if len(plain) < 5 {
			return nil, ErrHeaderTruncated
		}
		headLen := int(binary.BigEndian.Uint32(plain[1:5]))
		if headLen < 0 || 5+headLen > len(plain) {
			return nil, ErrHeaderTruncated
		}
		v, err := jsonx.Parse([]byte(textDecode(plain[5 : 5+headLen])))
		if err != nil {
			return nil, err
		}
		frame, ok := jsonx.AsObject(v)
		if !ok {
			frame = jsonx.NewObject()
		}
		field := frame.Val("$")
		frame.Delete("$")
		compressed := frame.Val("z") == 1.0
		frame.Delete("z")
		var payload []byte
		if compressed {
			inflated, err := inflateRaw(plain[5+headLen:])
			if err != nil {
				return nil, err
			}
			payload = inflated
		} else {
			payload = append([]byte(nil), plain[5+headLen:]...)
		}
		if field == "s" {
			frame.Set("s", textDecode(payload))
		} else {
			frame.Set("b", payload)
		}
		return frame, nil
	}
	v, err := jsonx.Parse([]byte(textDecode(plain)))
	if err != nil {
		return nil, err
	}
	frame, ok := jsonx.AsObject(v)
	if !ok {
		return jsonx.NewObject(), nil
	}
	if s, ok := frame.Val("b").(string); ok {
		b, err := B64uDecode(s)
		if err != nil {
			return nil, errors.New("The string to be decoded is not correctly encoded.")
		}
		frame.Set("b", b)
	}
	return frame, nil
}
