// CryptoKit port of shared/lib/relayE2E/crypto.ts. Byte-for-byte compatible
// with the desktop responder (electron/relay-e2e-responder.ts).
//
//   protocol label   alma-relay-e2e/v1
//   ECDH             P-256, uncompressed 65-byte points on the wire
//   KDF              HKDF-SHA256, salt = utf8(connect code)
//   AEAD             AES-256-GCM, nonce = 4 zero bytes || BE u64 counter
//   routing token    HKDF(ikm: utf8(code), salt: "alma-relay-e2e/v1/routing", 16 bytes)

import CryptoKit
import Foundation

enum RelayCrypto {
    static let protocolLabel = "alma-relay-e2e/v1"

    static func routingToken(code: String) -> String {
        let key = HKDF<SHA256>.deriveKey(
            inputKeyMaterial: SymmetricKey(data: Data(code.utf8)),
            salt: Data("\(protocolLabel)/routing".utf8),
            info: Data(),
            outputByteCount: 16
        )
        return Base64URL.encode(key.withUnsafeBytes { Data($0) })
    }

    /// What a Mac signs when it answers for a code it replaced (pairingReplacedProof
    /// in shared/lib/relayE2E/crypto.ts). Only the old code's holder can make it,
    /// so the relay cannot talk the phone into giving up.
    static func pairingReplacedProof(code: String, nonce: Data) -> Data {
        let mac = HMAC<SHA256>.authenticationCode(for: Data("alma-pairing-replaced".utf8) + nonce, using: SymmetricKey(data: Data(code.utf8)))
        return Data(mac)
    }

    static func randomNonce16() -> Data {
        var bytes = [UInt8](repeating: 0, count: 16)
        _ = SecRandomCopyBytes(kSecRandomDefault, bytes.count, &bytes)
        return Data(bytes)
    }

    struct SessionKeys {
        let c2s: SymmetricKey
        let s2c: SymmetricKey
        let confirmResponder: Data
        let confirmInitiator: Data
    }

    /// Derive the four session secrets. Public keys and nonces are passed by
    /// role (initiator/responder), never by who-sent-what.
    static func deriveSessionKeys(
        privateKey: P256.KeyAgreement.PrivateKey,
        peerPublicKeyRaw: Data,
        code: String,
        initiatorPublicKeyRaw: Data,
        responderPublicKeyRaw: Data,
        initiatorNonce: Data,
        responderNonce: Data
    ) throws -> SessionKeys {
        let peer = try P256.KeyAgreement.PublicKey(x963Representation: peerPublicKeyRaw)
        let shared = try privateKey.sharedSecretFromKeyAgreement(with: peer)
        let ikm = shared.withUnsafeBytes { SymmetricKey(data: Data($0)) }

        var transcriptInput = Data(protocolLabel.utf8)
        transcriptInput.append(initiatorPublicKeyRaw)
        transcriptInput.append(responderPublicKeyRaw)
        transcriptInput.append(initiatorNonce)
        transcriptInput.append(responderNonce)
        let transcript = Data(SHA256.hash(data: transcriptInput))
        let salt = Data(code.utf8)

        func derive(_ label: String) -> Data {
            let key = HKDF<SHA256>.deriveKey(
                inputKeyMaterial: ikm,
                salt: salt,
                info: Data(label.utf8) + transcript,
                outputByteCount: 32
            )
            return key.withUnsafeBytes { Data($0) }
        }

        return SessionKeys(
            c2s: SymmetricKey(data: derive("c2s|")),
            s2c: SymmetricKey(data: derive("s2c|")),
            confirmResponder: derive("confirm-r|"),
            confirmInitiator: derive("confirm-i|")
        )
    }

    static func timingSafeEqual(_ a: Data, _ b: Data) -> Bool {
        guard a.count == b.count else { return false }
        var diff: UInt8 = 0
        for (x, y) in zip(a, b) { diff |= x ^ y }
        return diff == 0
    }
}

/// One direction of AEAD traffic. Frames are `nonce(12) || ciphertext || tag`,
/// which is exactly CryptoKit's `combined` layout. Must be driven from one
/// actor so the counter and frame order stay aligned.
struct AeadStream: Sendable {
    private let key: SymmetricKey
    private var counter: UInt64 = 0
    /// The counter `openInOrder` expects next.
    private var next: UInt64 = 0

    init(key: SymmetricKey) { self.key = key }

    mutating func seal(_ plaintext: Data) throws -> Data {
        var nonce = Data(repeating: 0, count: 4)
        var be = counter.bigEndian
        withUnsafeBytes(of: &be) { nonce.append(contentsOf: $0) }
        counter += 1
        let box = try AES.GCM.seal(plaintext, using: key, nonce: try AES.GCM.Nonce(data: nonce))
        guard let combined = box.combined else { throw RelayError.crypto("seal produced no combined frame") }
        return combined
    }

    func open(_ frame: Data) throws -> Data {
        guard frame.count >= 12 + 16 else { throw RelayError.crypto("E2E frame too short") }
        let box = try AES.GCM.SealedBox(combined: frame)
        return try AES.GCM.open(box, using: key)
    }

    /// `open` that also requires the frames numbered 0, 1, 2… with none
    /// missing: a frame lost on the way fails the next one.
    mutating func openInOrder(_ frame: Data) throws -> Data {
        guard frame.count >= 12 + 16 else { throw RelayError.crypto("E2E frame too short") }
        let got = frame[frame.startIndex + 4 ..< frame.startIndex + 12].reduce(UInt64(0)) { $0 << 8 | UInt64($1) }
        guard got == next else { throw RelayError.crypto("E2E frame out of order (expected #\(next), got #\(got))") }
        let plaintext = try open(frame)
        next += 1
        return plaintext
    }
}

enum Base64URL {
    /// Unpadded base64url, which is what the phone always emits.
    static func encode(_ data: Data) -> String {
        data.base64EncodedString()
            .replacingOccurrences(of: "+", with: "-")
            .replacingOccurrences(of: "/", with: "_")
            .replacingOccurrences(of: "=", with: "")
    }

    /// Tolerant: accepts base64url and standard base64, padded or not. The
    /// Mac encodes inner payloads with Node's padded standard alphabet.
    static func decode(_ text: String) -> Data? {
        var s = text.replacingOccurrences(of: "-", with: "+").replacingOccurrences(of: "_", with: "/")
        let rem = s.count % 4
        if rem != 0 { s += String(repeating: "=", count: 4 - rem) }
        return Data(base64Encoded: s)
    }
}

enum RelayError: Error, LocalizedError, Sendable {
    case invalidPairing
    case notConnected
    case timeout
    case handshake(String)
    case crypto(String)
    case peer(String)
    case closed(String)
    /// The tunnel went away before the request was handed to it: nothing
    /// of it reached the Mac, so it is safe to send again.
    case unsent(String)
    case upstream(String)
    /// The Mac replaced this pairing code; only pairing again helps.
    case pairingReplaced

    var errorDescription: String? {
        switch self {
        case .invalidPairing: return String(localized: "The pairing link is invalid.")
        case .notConnected: return String(localized: "Not connected to your computer.")
        case .timeout: return String(localized: "Encrypted relay connection timed out.")
        case .pairingReplaced: return String(localized: "This computer's pairing code was changed. Pair again.")
        case .handshake(let m), .crypto(let m), .peer(let m), .closed(let m), .unsent(let m), .upstream(let m): return m
        }
    }
}
