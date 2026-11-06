// Plaintext layout of the inner frames inside the E2E AEAD envelope.
//
// Two encodings share one envelope, told apart by the first byte:
//
//   JSON    `{...}`                         every peer understands it; bytes
//                                           travel as base64 in `b`
//   binary  0x00 | u32 BE headerLen | header JSON | payload
//                                           the header is the frame without its
//                                           bytes field, plus `"$": "b" | "s"`
//                                           naming the field the payload fills
//                                           (`b` raw bytes, `s` UTF-8 text)
//
// The binary form is only sent to a peer that offered `bin: 1` in its
// handshake `hi`, so an older phone or desktop keeps getting JSON. Decoding
// accepts both forms either way. Callers always see `b` as a Uint8Array.

import { b64uDecode, b64uEncode } from './crypto';

export type InnerFrame = Record<string, unknown>;

/** Handshake `hi` field that offers / accepts binary inner frames. */
export const BINARY_FRAMES_FIELD = 'bin';
/**
 * Handshake `hi` field that offers / accepts streamed request bodies: an
 * `hreq` with `stream: true` and no `b`, then `hbody` frames carrying the
 * body, then `hreqend`; the responder paces it with `hack {n}`.
 */
export const STREAMED_BODIES_FIELD = 'sb';
/**
 * Handshake `hi` field that offers / accepts a response window: the
 * initiator acknowledges the `hchunk` bytes it has taken in with `hrack {n}`
 * (counted over every response, cancelled ones included), and the responder
 * keeps at most RESPONSE_WINDOW_BYTES of them unacknowledged. Without it the
 * responder could only see its own socket drain, so on a slow downlink the
 * relay queued whole bodies ahead of every other answer.
 */
export const RESPONSE_WINDOW_FIELD = 'rw';
const MARKER = 0x00;

const enc = new TextEncoder();
const dec = new TextDecoder();

function asBytes(value: unknown): Uint8Array | null {
    if (value instanceof Uint8Array) return value;
    if (value instanceof ArrayBuffer) return new Uint8Array(value);
    if (ArrayBuffer.isView(value)) return new Uint8Array(value.buffer, value.byteOffset, value.byteLength);
    return null;
}

export function encodeInnerFrame(frame: InnerFrame, binary: boolean): Uint8Array {
    const bytes = asBytes(frame.b);
    if (binary) {
        let field: 'b' | 's' | null = null;
        let payload: Uint8Array | null = null;
        if (bytes) {
            field = 'b';
            payload = bytes;
        } else if (frame.t === 'wmsg' && typeof frame.s === 'string') {
            field = 's';
            payload = enc.encode(frame.s);
        }
        if (field && payload) {
            const header: InnerFrame = { ...frame, $: field };
            delete header[field];
            const head = enc.encode(JSON.stringify(header));
            const out = new Uint8Array(5 + head.length + payload.length);
            out[0] = MARKER;
            new DataView(out.buffer).setUint32(1, head.length);
            out.set(head, 5);
            out.set(payload, 5 + head.length);
            return out;
        }
    }
    if (bytes) return enc.encode(JSON.stringify({ ...frame, b: b64uEncode(bytes) }));
    return enc.encode(JSON.stringify(frame));
}

export function decodeInnerFrame(plaintext: Uint8Array): InnerFrame {
    if (plaintext.length > 0 && plaintext[0] === MARKER) {
        if (plaintext.length < 5) throw new Error('E2E frame header truncated');
        const view = new DataView(plaintext.buffer, plaintext.byteOffset, plaintext.byteLength);
        const headLen = view.getUint32(1);
        if (5 + headLen > plaintext.length) throw new Error('E2E frame header truncated');
        const frame = JSON.parse(dec.decode(plaintext.subarray(5, 5 + headLen))) as InnerFrame;
        const field = frame.$;
        delete frame.$;
        const payload = plaintext.slice(5 + headLen);
        if (field === 's') frame.s = dec.decode(payload);
        else frame.b = payload;
        return frame;
    }
    const frame = JSON.parse(dec.decode(plaintext)) as InnerFrame;
    if (typeof frame.b === 'string') frame.b = b64uDecode(frame.b);
    return frame;
}
