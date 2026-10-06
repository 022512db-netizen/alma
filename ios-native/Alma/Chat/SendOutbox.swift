// Sent messages the Mac has not acknowledged yet, per thread. The composer
// clears the moment the reader sends, so until the Mac echoes the message
// back this is the only copy: kept in UserDefaults, it survives the app
// being closed or killed while the link is down, and the chat restores it
// as an unsent bubble with Retry (Discord report: a message sent during a
// ten-minute disconnect was simply gone). Attachments are not kept.

import Foundation

enum SendOutbox {
    struct Entry: Codable, Equatable {
        let id: String
        let text: String
        let at: Date
    }

    private static let key = "chat.outbox"
    /// Older than this, an unsent message is stale enough to drop.
    private static let maxAge: TimeInterval = 7 * 24 * 3600

    static func entries(_ threadId: String) -> [Entry] {
        let cutoff = Date().addingTimeInterval(-maxAge)
        return (load()[threadId] ?? []).filter { $0.at > cutoff }
    }

    static func put(_ threadId: String, id: String, text: String) {
        guard !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return }
        var all = load()
        var list = all[threadId] ?? []
        list.removeAll { $0.id == id }
        list.append(Entry(id: id, text: text, at: Date()))
        all[threadId] = list
        store(all)
    }

    static func remove(_ threadId: String, id: String) {
        var all = load()
        guard var list = all[threadId], list.contains(where: { $0.id == id }) else { return }
        list.removeAll { $0.id == id }
        all[threadId] = list.isEmpty ? nil : list
        store(all)
    }

    private static func load() -> [String: [Entry]] {
        guard let data = UserDefaults.standard.data(forKey: key) else { return [:] }
        do {
            return try JSONDecoder().decode([String: [Entry]].self, from: data)
        } catch {
            // Unreadable (an older shape): start over rather than fail sends.
            return [:]
        }
    }

    private static func store(_ all: [String: [Entry]]) {
        do {
            UserDefaults.standard.set(try JSONEncoder().encode(all), forKey: key)
        } catch {
            // Encoding plain strings and dates cannot fail in practice; the
            // in-memory bubble and Retry still cover this session.
        }
    }
}
