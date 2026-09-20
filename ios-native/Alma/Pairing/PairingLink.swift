// The Mac's Remote Access screen shows a QR that encodes a deep link; the
// same link is what the user pastes when the camera route isn't available.
//
//   plaintext: alma://connect?u=<https relay connect URL>
//   encrypted: alma://connect?u=<relay origin>&k=<connect code>&e2e=1

import Foundation

struct PairingLink: Equatable, Sendable {
    /// Relay origin (E2E) or the full connect URL (plaintext).
    let target: URL
    let e2e: Bool
    let code: String

    var host: String { target.host ?? target.absoluteString }

    static func parse(_ raw: String) -> PairingLink? {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let components = URLComponents(string: trimmed),
              components.scheme?.lowercased() == "alma" else { return nil }
        let route = components.host ?? components.path.trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        guard route == "connect" else { return nil }
        let items = components.queryItems ?? []
        guard let u = items.first(where: { $0.name == "u" })?.value,
              let target = URL(string: u),
              let scheme = target.scheme?.lowercased(),
              scheme == "https" || scheme == "http" else { return nil }
        let e2e = items.first(where: { $0.name == "e2e" })?.value == "1"
        let code = items.first(where: { $0.name == "k" })?.value ?? ""
        return PairingLink(target: target, e2e: e2e && !code.isEmpty, code: code)
    }
}

/// Persisted pairing. The connect code lives in the Keychain; the target and
/// mode live in UserDefaults because they are not secret.
struct Pairing: Equatable, Sendable {
    let link: PairingLink
    let pairedAt: Date

    private static let targetKey = "pairing.target"
    private static let e2eKey = "pairing.e2e"
    private static let dateKey = "pairing.date"
    private static let codeKey = "connectCode"

    static func load() -> Pairing? {
        let d = UserDefaults.standard
        guard let raw = d.string(forKey: targetKey), let target = URL(string: raw) else { return nil }
        let e2e = d.bool(forKey: e2eKey)
        let code = e2e ? (Keychain.get(codeKey) ?? "") : ""
        if e2e && code.isEmpty { return nil }
        let date = d.object(forKey: dateKey) as? Date ?? .distantPast
        return Pairing(link: PairingLink(target: target, e2e: e2e, code: code), pairedAt: date)
    }

    static func save(_ link: PairingLink) throws -> Pairing {
        let d = UserDefaults.standard
        d.set(link.target.absoluteString, forKey: targetKey)
        d.set(link.e2e, forKey: e2eKey)
        let now = Date()
        d.set(now, forKey: dateKey)
        if link.e2e {
            try Keychain.set(link.code, for: codeKey)
        } else {
            Keychain.remove(codeKey)
        }
        return Pairing(link: link, pairedAt: now)
    }

    static func clear() {
        let d = UserDefaults.standard
        d.removeObject(forKey: targetKey)
        d.removeObject(forKey: e2eKey)
        d.removeObject(forKey: dateKey)
        Keychain.remove(codeKey)
    }
}
