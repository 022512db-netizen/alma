package relaye2e

import (
	"bytes"
	"encoding/binary"
	"errors"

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
)

const marker = 0x00

// Frame bytes travel in `b` as []byte; everything else is plain jsonx.

// EncodeInnerFrame is encodeInnerFrame: JSON with `b` as base64url, or,
// when binary was agreed, 0x00 | u32 BE headLen | header JSON | payload
// with the header naming the payload field in `$`.
func EncodeInnerFrame(frame *jsonx.Object, bin bool) []byte {
	bs, hasBytes := frame.Val("b").([]byte)
	if bin {
		field := ""
		var payload []byte
		if hasBytes {
			field, payload = "b", bs
		} else if s, ok := frame.Val("s").(string); ok && frame.Val("t") == "wmsg" {
			field, payload = "s", utf8Bytes(s)
		}
		if field != "" {
			header := frame.Clone()
			header.Set("$", field)
			header.Delete(field)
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
// becomes U+FFFD.
func utf8Bytes(s string) []byte { return []byte(jsonx.DecodeUTF8([]byte(s))) }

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
		payload := append([]byte(nil), plain[5+headLen:]...)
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
