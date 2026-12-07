// JCA port of Relay/RelayCrypto.swift (itself a port of
// shared/lib/relayE2E/crypto.ts). Byte-for-byte compatible with the desktop
// responder (electron/relay-e2e-responder.ts).
//
//   protocol label   alma-relay-e2e/v1
//   ECDH             P-256, uncompressed 65-byte points on the wire
//   KDF              HKDF-SHA256, salt = utf8(connect code)
//   AEAD             AES-256-GCM, nonce = 4 zero bytes || BE u64 counter
//   routing token    HKDF(ikm: utf8(code), salt: "alma-relay-e2e/v1/routing", 16 bytes)

package me.yetone.alma.relay

import java.math.BigInteger
import java.security.AlgorithmParameters
import java.security.KeyFactory
import java.security.KeyPair
import java.security.KeyPairGenerator
import java.security.MessageDigest
import java.security.SecureRandom
import java.security.interfaces.ECPublicKey
import java.security.spec.ECGenParameterSpec
import java.security.spec.ECParameterSpec
import java.security.spec.ECPoint
import java.security.spec.ECPublicKeySpec
import javax.crypto.Cipher
import javax.crypto.KeyAgreement
import javax.crypto.Mac
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.SecretKeySpec

object RelayCrypto {
    const val PROTOCOL_LABEL = "alma-relay-e2e/v1"
    private val random = SecureRandom()

    fun routingToken(code: String): String =
        Base64URL.encode(hkdf(code.toByteArray(), "$PROTOCOL_LABEL/routing".toByteArray(), ByteArray(0), 16))

    fun randomNonce16(): ByteArray = ByteArray(16).also { random.nextBytes(it) }

    /** The `err` a Mac answers with for a code it replaced (PAIRING_REPLACED in shared/lib/relayE2E/session.ts). */
    const val PAIRING_REPLACED = "pairing-replaced"

    /**
     * What a Mac signs when it answers for a code it replaced
     * (pairingReplacedProof in shared/lib/relayE2E/crypto.ts): HMAC-SHA256 keyed
     * with the old code over "alma-pairing-replaced" + the phone's nonce. Only
     * the old code's holder can make it, so the relay cannot talk the phone
     * into giving up a pairing.
     */
    fun pairingReplacedProof(code: String, nonce: ByteArray): ByteArray =
        hmacSha256(code.toByteArray(), "alma-pairing-replaced".toByteArray() + nonce)

    /** Whether a handshake `err` frame proves [code] was replaced on the Mac. */
    fun isPairingReplaced(err: me.yetone.alma.support.JsonValue, code: String, nonce: ByteArray): Boolean {
        if (err["message"]?.string != PAIRING_REPLACED) return false
        val proof = err["proof"]?.string?.let { Base64URL.decode(it) } ?: return false
        return timingSafeEqual(proof, pairingReplacedProof(code, nonce))
    }

    fun sha256(vararg parts: ByteArray): ByteArray {
        val md = MessageDigest.getInstance("SHA-256")
        parts.forEach { md.update(it) }
        return md.digest()
    }

    fun hmacSha256(key: ByteArray, data: ByteArray): ByteArray {
        val mac = Mac.getInstance("HmacSHA256")
        mac.init(SecretKeySpec(if (key.isEmpty()) ByteArray(32) else key, "HmacSHA256"))
        return mac.doFinal(data)
    }

    /** RFC 5869. An empty salt is HashLen zero bytes, as CryptoKit does. */
    fun hkdf(ikm: ByteArray, salt: ByteArray, info: ByteArray, length: Int): ByteArray {
        val prk = hmacSha256(salt, ikm)
        val out = java.io.ByteArrayOutputStream()
        var t = ByteArray(0)
        var i = 1
        while (out.size() < length) {
            t = hmacSha256(prk, t + info + byteArrayOf(i.toByte()))
            out.write(t)
            i++
        }
        return out.toByteArray().copyOf(length)
    }

    private val p256: ECParameterSpec by lazy {
        val p = AlgorithmParameters.getInstance("EC")
        p.init(ECGenParameterSpec("secp256r1"))
        p.getParameterSpec(ECParameterSpec::class.java)
    }

    fun generateKeyPair(): KeyPair =
        KeyPairGenerator.getInstance("EC").apply { initialize(ECGenParameterSpec("secp256r1"), random) }.generateKeyPair()

    /** Uncompressed X9.63: 0x04 || X(32) || Y(32). */
    fun rawPublicKey(kp: KeyPair): ByteArray {
        val w = (kp.public as ECPublicKey).w
        return byteArrayOf(4) + fixed32(w.affineX) + fixed32(w.affineY)
    }

    private fun fixed32(n: BigInteger): ByteArray {
        val b = n.toByteArray()
        return when {
            b.size == 32 -> b
            b.size > 32 -> b.copyOfRange(b.size - 32, b.size)
            else -> ByteArray(32 - b.size) + b
        }
    }

    fun publicKeyFromRaw(raw: ByteArray): ECPublicKey {
        if (raw.size != 65 || raw[0] != 4.toByte()) throw RelayError.Crypto("Bad peer public key")
        val x = BigInteger(1, raw.copyOfRange(1, 33))
        val y = BigInteger(1, raw.copyOfRange(33, 65))
        return KeyFactory.getInstance("EC").generatePublic(ECPublicKeySpec(ECPoint(x, y), p256)) as ECPublicKey
    }

    class SessionKeys(
        val c2s: ByteArray,
        val s2c: ByteArray,
        val confirmResponder: ByteArray,
        val confirmInitiator: ByteArray,
    )

    /** Derive the four session secrets. Public keys and nonces are passed by
     *  role (initiator/responder), never by who-sent-what. */
    fun deriveSessionKeys(
        keyPair: KeyPair,
        peerPublicKeyRaw: ByteArray,
        code: String,
        initiatorPublicKeyRaw: ByteArray,
        responderPublicKeyRaw: ByteArray,
        initiatorNonce: ByteArray,
        responderNonce: ByteArray,
    ): SessionKeys {
        val ka = KeyAgreement.getInstance("ECDH")
        ka.init(keyPair.private)
        ka.doPhase(publicKeyFromRaw(peerPublicKeyRaw), true)
        val ikm = ka.generateSecret()
        val transcript = sha256(PROTOCOL_LABEL.toByteArray(), initiatorPublicKeyRaw, responderPublicKeyRaw, initiatorNonce, responderNonce)
        val salt = code.toByteArray()
        fun derive(label: String) = hkdf(ikm, salt, label.toByteArray() + transcript, 32)
        return SessionKeys(derive("c2s|"), derive("s2c|"), derive("confirm-r|"), derive("confirm-i|"))
    }

    fun timingSafeEqual(a: ByteArray, b: ByteArray): Boolean {
        if (a.size != b.size) return false
        var diff = 0
        for (i in a.indices) diff = diff or (a[i].toInt() xor b[i].toInt())
        return diff == 0
    }
}

/** Which counters one receive direction accepted: a DTLS/IPsec-style sliding
 *  window (yetone/alma-relay#2). A counter accepted before, or older than the
 *  window, is a replay; gaps (frames lost on the way) pass, and so does
 *  reordering inside the window (desktops before 0.4.40 sealed concurrently
 *  and could send a few frames out of order). Counters are unsigned. */
class ReplayWindow {
    /** One past the newest accepted counter. */
    var next: Long = 0
        private set
    /** Bit c % SIZE for each accepted c in [next - SIZE, next). */
    private val seen = LongArray(SIZE / 64)

    fun fresh(c: Long): Boolean {
        if (c.toULong() >= next.toULong()) return true
        if ((next - c).toULong() > SIZE.toULong()) return false
        val i = slot(c)
        return seen[i / 64] and (1L shl (i % 64)) == 0L
    }

    /** Record [c], which passed [fresh] and authenticated. */
    fun accept(c: Long) {
        if (c.toULong() >= next.toULong()) {
            if ((c - next).toULong() >= SIZE.toULong()) {
                seen.fill(0)
            } else {
                // The skipped counters' slots stand for them now, not for the ones a window ago.
                var n = next
                while (n != c) {
                    val i = slot(n)
                    seen[i / 64] = seen[i / 64] and (1L shl (i % 64)).inv()
                    n += 1
                }
            }
            next = c + 1
        }
        val i = slot(c)
        seen[i / 64] = seen[i / 64] or (1L shl (i % 64))
    }

    private fun slot(c: Long): Int = (c and (SIZE - 1).toLong()).toInt()

    companion object {
        const val SIZE = 1024
    }
}

/** One direction of AEAD traffic. Frames are `nonce(12) || ciphertext || tag`.
 *  Must be driven from one confined context so counter and frame order agree.
 *  The receiving side keeps a replay window; a stream lives for one handshake,
 *  so new keys always come with a new window. */
class AeadStream(key: ByteArray) {
    private val key = SecretKeySpec(key, "AES")
    private var counter: Long = 0
    private val window = ReplayWindow()

    fun seal(plaintext: ByteArray): ByteArray {
        val nonce = ByteArray(12)
        var c = counter
        for (i in 11 downTo 4) {
            nonce[i] = (c and 0xff).toByte(); c = c ushr 8
        }
        counter += 1
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.ENCRYPT_MODE, key, GCMParameterSpec(128, nonce))
        return nonce + cipher.doFinal(plaintext)
    }

    /** Decrypt one frame, or null for a replay: a frame whose counter was
     *  already accepted, or is older than the window. A replay is dropped,
     *  never fails the session (that would hand the relay a kill switch). */
    fun open(frame: ByteArray): ByteArray? {
        if (frame.size < 12 + 16) throw RelayError.Crypto("E2E frame too short")
        val c = counterOf(frame)
        if (!window.fresh(c)) return null
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.DECRYPT_MODE, key, GCMParameterSpec(128, frame, 0, 12))
        val plaintext = try {
            cipher.doFinal(frame, 12, frame.size - 12)
        } catch (t: Throwable) {
            throw RelayError.Crypto("E2E frame failed authentication")
        }
        window.accept(c)
        return plaintext
    }

    /** [open] that also requires the frames numbered 0, 1, 2… with none
     *  missing: a frame lost on the way fails the next one. A frame from
     *  before the expected one is a replay: null, as with [open]. */
    fun openInOrder(frame: ByteArray): ByteArray? {
        if (frame.size < 12 + 16) throw RelayError.Crypto("E2E frame too short")
        val got = counterOf(frame)
        val next = window.next
        if (got.toULong() > next.toULong()) throw RelayError.Crypto("E2E frame out of order (expected #${next.toULong()}, got #${got.toULong()})")
        return open(frame)
    }

    companion object {
        /** The counter in a sealed frame's nonce (bytes 4-11, big-endian). */
        fun counterOf(frame: ByteArray): Long {
            var c = 0L
            for (i in 4 until 12) c = (c shl 8) or (frame[i].toLong() and 0xff)
            return c
        }
    }
}

object Base64URL {
    /** Unpadded base64url, which is what the phone always emits. */
    fun encode(data: ByteArray): String =
        java.util.Base64.getUrlEncoder().withoutPadding().encodeToString(data)

    /** Tolerant: accepts base64url and standard base64, padded or not. */
    fun decode(text: String): ByteArray? {
        var s = text.replace('-', '+').replace('_', '/').trimEnd('=')
        val rem = s.length % 4
        if (rem != 0) s += "=".repeat(4 - rem)
        return try {
            java.util.Base64.getDecoder().decode(s)
        } catch (_: Throwable) {
            null
        }
    }
}

sealed class RelayError(message: String) : Exception(message) {
    class InvalidPairing : RelayError("The pairing link is invalid.")
    class NotConnected : RelayError("Not connected to your computer.")
    class Timeout : RelayError("Encrypted relay connection timed out.")
    class Handshake(m: String) : RelayError(m)
    class Crypto(m: String) : RelayError(m)
    class Peer(m: String) : RelayError(m)
    class Closed(m: String) : RelayError(m)
    /** The tunnel went away before the request was handed to it: nothing of it reached the Mac. */
    class Unsent(m: String) : RelayError(m)
    class Upstream(m: String) : RelayError(m)
    /** The Mac replaced this pairing code; only pairing again helps. */
    class PairingReplaced : RelayError("This computer's pairing code was changed. Pair again.")
}
