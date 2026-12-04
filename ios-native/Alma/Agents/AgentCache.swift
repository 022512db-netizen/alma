import Foundation

/// What the Agents tab last saw of a Mac, kept on disk so a cold start
/// shows the list and the open chat at once while the link comes up.
/// Only a stand-in: the first live snapshot or page replaces it.
struct AgentCache: Sendable {
    let dir: URL

    /// One folder per paired Mac.
    init?(pairing: String?) {
        guard let pairing, let base = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask).first else { return nil }
        let safe = pairing.unicodeScalars.map { CharacterSet.alphanumerics.contains($0) ? String($0) : "_" }.joined()
        dir = base.appendingPathComponent("agents", isDirectory: true).appendingPathComponent(safe, isDirectory: true)
    }

    init(dir: URL) { self.dir = dir }

    func snapshot() -> JSONValue? { read("snapshot.json") }
    func save(snapshot: JSONValue) { write(snapshot, "snapshot.json") }

    /// Finished panes the user has opened, so they stay out of Needs You
    /// after the app is closed.
    func readDone() -> Set<String> { Set((read("read-done.json")?.array ?? []).compactMap(\.string)) }
    func save(readDone: Set<String>) { write(.array(readDone.sorted().map { .string($0) }), "read-done.json") }

    /// What the user marked handled in Needs You (`HerdrPane.attentionKey`).
    func handled() -> Set<String> { Set((read("handled.json")?.array ?? []).compactMap(\.string)) }
    func save(handled: Set<String>) { write(.array(handled.sorted().map { .string($0) }), "handled.json") }

    func chat(_ pane: String) -> JSONValue? { read(Self.chatFile(pane)) }
    func save(chat page: JSONValue, pane: String) { write(page, Self.chatFile(pane)) }

    /// Chats of panes that are gone.
    func prune(keeping panes: Set<String>) {
        let keep = Set(panes.map(Self.chatFile))
        let io = Self.io
        let dir = dir
        io.async {
            let names = (try? FileManager.default.contentsOfDirectory(atPath: dir.path)) ?? []
            for name in names where name.hasPrefix("chat-") && !keep.contains(name) {
                try? FileManager.default.removeItem(at: dir.appendingPathComponent(name))
            }
        }
    }

    static func chatFile(_ pane: String) -> String {
        "chat-" + pane.unicodeScalars.map { CharacterSet.alphanumerics.contains($0) ? String($0) : "_" }.joined() + ".json"
    }

    private static let io = DispatchQueue(label: "me.yetone.alma.agent-cache", qos: .utility)

    private func read(_ name: String) -> JSONValue? {
        guard let data = try? Data(contentsOf: dir.appendingPathComponent(name)) else { return nil }
        return JSONValue.parse(data)
    }

    /// Encoded on the queue, not the caller's thread: every herdr snapshot
    /// and delta lands here from the main actor, and a Mac with a hundred
    /// panes made each one a main-thread encode of the whole snapshot.
    private func write(_ value: JSONValue, _ name: String) {
        let dir = dir
        Self.io.async {
            let data = value.encoded()
            try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
            try? data.write(to: dir.appendingPathComponent(name), options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
        }
    }
}
