package me.yetone.alma.relay

import me.yetone.alma.support.JsonValue

/**
 * Plaintext layout of inner frames inside the E2E AEAD envelope.
 * Exact byte-for-byte port of `ios-native/Alma/Relay/InnerFrame.swift` and
 * `shared/lib/relayE2E/frames.ts`:
 *
 *   JSON    `{...}`   bytes travel as base64url in `"b"`; every Mac understands it
 *   binary  `0x00 | u32 BE headerLen | header JSON | payload`
 *           header is the frame without its payload field, plus `"$": "b"` (raw bytes)
 *           or `"$": "s"` (UTF-8 text) naming the field the payload fills.
 *
 * Binary goes out only when the Mac answered our `hi` with `bin: 1`, so older
 * Macs keep getting JSON. Decoding accepts either form seamlessly.
 */
object InnerFrame {
    const val BINARY_FIELD = "bin"
    private const val MARKER: Byte = 0x00

    data class Decoded(
        val header: JsonValue.Obj,
        val bytes: ByteArray? = null,
        val textPayload: String? = null,
    )

    /** Encode a frame carrying optional raw binary [bytes] (field `"b"`) or UTF-8 [textPayload] (field `"s"` for `wmsg`). */
    fun encode(
        fields: List<Pair<String, Any?>>,
        binary: Boolean,
        bytes: ByteArray? = null,
        textPayload: String? = null,
    ): ByteArray {
        if (binary && (bytes != null || textPayload != null)) {
            val fieldName: String
            val payload: ByteArray
            if (bytes != null) {
                fieldName = "b"
                payload = bytes
            } else {
                fieldName = "s"
                payload = textPayload!!.toByteArray(Charsets.UTF_8)
            }
            val headFields = ArrayList<Pair<String, Any?>>(fields.size + 1)
            headFields.addAll(fields)
            headFields.add("$" to fieldName)
            val head = JsonValue.of(*headFields.toTypedArray()).encoded()
            val headLen = head.size
            val out = ByteArray(5 + headLen + payload.size)
            out[0] = MARKER
            out[1] = ((headLen ushr 24) and 0xFF).toByte()
            out[2] = ((headLen ushr 16) and 0xFF).toByte()
            out[3] = ((headLen ushr 8) and 0xFF).toByte()
            out[4] = (headLen and 0xFF).toByte()
            System.arraycopy(head, 0, out, 5, headLen)
            System.arraycopy(payload, 0, out, 5 + headLen, payload.size)
            return out
        }
        if (bytes != null || textPayload != null) {
            val all = ArrayList<Pair<String, Any?>>(fields.size + 1)
            all.addAll(fields)
            if (bytes != null) all.add("b" to Base64URL.encode(bytes))
            else if (textPayload != null) all.add("s" to textPayload)
            return JsonValue.of(*all.toTypedArray()).encoded()
        }
        return JsonValue.of(*fields.toTypedArray()).encoded()
    }

    /** Decode either binary (`0x00 ...`) or JSON plaintext inner frame. */
    fun decode(plaintext: ByteArray): Decoded? {
        if (plaintext.isEmpty()) return null
        if (plaintext[0] == MARKER) {
            if (plaintext.size < 5) throw RelayError.Crypto("E2E frame header truncated")
            val headLen = ((plaintext[1].toInt() and 0xFF) shl 24) or
                ((plaintext[2].toInt() and 0xFF) shl 16) or
                ((plaintext[3].toInt() and 0xFF) shl 8) or
                (plaintext[4].toInt() and 0xFF)
            if (headLen < 0 || 5 + headLen > plaintext.size) throw RelayError.Crypto("E2E frame header truncated")
            val headJson = String(plaintext, 5, headLen, Charsets.UTF_8)
            val obj = JsonValue.parse(headJson) as? JsonValue.Obj
                ?: throw RelayError.Crypto("E2E frame header is not an object")
            val payloadOffset = 5 + headLen
            val payloadLen = plaintext.size - payloadOffset
            val field = obj["$"]?.string
            return if (field == "s") {
                Decoded(obj, textPayload = String(plaintext, payloadOffset, payloadLen, Charsets.UTF_8))
            } else {
                Decoded(obj, bytes = plaintext.copyOfRange(payloadOffset, plaintext.size))
            }
        }
        val obj = JsonValue.parse(plaintext) as? JsonValue.Obj ?: return null
        return Decoded(obj)
    }
}
