// Unsent composer text per thread. The composer is rebuilt every time a
// chat is pushed, so without this a half-written message vanished as soon as
// the reader went back to the thread list. Kept in UserDefaults so it also
// survives the app being closed; attachments are not kept.

import Foundation

enum ComposerDrafts {
    private static let key = "composer.drafts"

    /// The draft in wire form (`@label` references materialized).
    static func load(_ threadId: String) -> String? {
        (UserDefaults.standard.dictionary(forKey: key) as? [String: String])?[threadId]
    }

    static func save(_ threadId: String, _ text: String) {
        let d = UserDefaults.standard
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
