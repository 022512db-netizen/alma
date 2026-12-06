// Unsent composer text per thread. The composer is rebuilt every time a
// chat is pushed, so without this a half-written message vanished as soon as
// the reader went back to the thread list. Kept in UserDefaults so it also
// survives the app being closed; attachments are not kept. Per paired
// computer (MacScope): thread ids are each computer's own.

import Foundation

enum ComposerDrafts {
    private static let base = "composer.drafts"

    /// The draft in wire form (`@label` references materialized).
    static func load(_ threadId: String, mac: String?, defaults: UserDefaults = .standard) -> String? {
        (defaults.dictionary(forKey: MacScope.key(base, mac)) as? [String: String])?[threadId]
    }

    /// Whether `threadId` currently holds a non-empty unsent draft (information
    /// scent on thread list rows, matching Desktop's `sbDraftPen`).
    static func hasDraft(_ threadId: String, mac: String?, defaults: UserDefaults = .standard) -> Bool {
        guard let raw = load(threadId, mac: mac, defaults: defaults) else { return false }
        return !raw.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    static func draftThreadIds(mac: String?, defaults: UserDefaults = .standard) -> Set<String> {
        guard let dict = defaults.dictionary(forKey: MacScope.key(base, mac)) as? [String: String] else { return [] }
        return Set(dict.compactMap { k, v in
            v.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? nil : k
        })
    }

    static func save(_ threadId: String, _ text: String, mac: String?, defaults d: UserDefaults = .standard) {
        let key = MacScope.key(base, mac)
        var all = (d.dictionary(forKey: key) as? [String: String]) ?? [:]
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        if trimmed.isEmpty {
            guard all.removeValue(forKey: threadId) != nil else { return }
        } else {
            guard all[threadId] != text else { return }
            all[threadId] = text
        }
        d.set(all, forKey: key)
    }
}

/// What was just sent, against a keyboard that puts it back in the field
/// once it has been cleared (a voice keyboard holding its words as marked
/// text commits them again). The guard was armed for 1.5 s only, and a
/// commit that lands later, as it can while the app is busy back from the
/// background, would have left a sent message in the field (Discord:
/// pseudoyu saw one stay; not reproduced). It now stays armed until the
/// first edit after the send, for at most `window`.
struct SentEcho {
    let text: String
    let at: Date

    static let window: TimeInterval = 30

    enum Verdict: Equatable {
        /// The field going empty (the send itself): stay armed.
        case ignore
        /// The sent words came back whole: clear the field.
        case drop
        /// Anything else is the reader typing: stop watching.
        case disarm
    }

    func judge(_ new: String, now: Date = Date()) -> Verdict {
        if new.isEmpty { return .ignore }
        guard now.timeIntervalSince(at) < Self.window else { return .disarm }
        return new.trimmingCharacters(in: .whitespacesAndNewlines) == text ? .drop : .disarm
    }
}
