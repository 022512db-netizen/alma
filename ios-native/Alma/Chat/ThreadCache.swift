import Foundation

/// What the phone last saw of a Mac's chats, kept on disk so a cold start
/// (or a Mac that is out of reach) shows the list and the open
/// conversation at once instead of a spinner while the link comes up.
/// Only a stand-in: the first answer from the Mac replaces it, through the
/// same ledger reconcile a live page uses, so nothing cached can outlive
/// what the Mac says.
struct ThreadCache: Sendable {
    let dir: URL

    /// The newest messages kept per conversation: what the first screen
    /// shows, not the whole history.
    static let messageLimit = 60
    /// Conversations kept; the least recently written go first.
    static let threadLimit = 40

    /// One folder per paired Mac.
    init?(pairing: String?) {
        guard let pairing, let base = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask).first else { return nil }
        dir = base.appendingPathComponent("threads", isDirectory: true).appendingPathComponent(Self.safe(pairing), isDirectory: true)
    }

    init(dir: URL) { self.dir = dir }

    // MARK: The list

    struct List: Sendable {
        var threads: [ChatThread]
        var workspaces: [Workspace]
    }

    func list() -> List? {
        guard let j = read("list.json") else { return nil }
        let threads = (j["threads"]?.array ?? []).compactMap(ChatThread.init)
        let workspaces = (j["workspaces"]?.array ?? []).compactMap(Workspace.init)
        guard !threads.isEmpty else { return nil }
        return List(threads: threads, workspaces: workspaces)
    }

    func save(threads: [ChatThread], workspaces: [Workspace]) {
        write(.object(["threads": .array(threads.map(\.cacheJSON)), "workspaces": .array(workspaces.map(\.cacheJSON))]), "list.json")
    }

    // MARK: One conversation

    struct Conversation {
        var thread: ChatThread
        var messages: [ChatMessage]
    }

    func conversation(_ threadId: String) -> Conversation? {
        guard let j = read(Self.threadFile(threadId)), let t = j["thread"].flatMap(ChatThread.init) else { return nil }
        let messages = (j["messages"]?.array ?? []).compactMap(ChatMessage.init)
        return Conversation(thread: t, messages: messages)
    }

    /// The tail of the conversation; optimistic bubbles stay out (the
    /// outbox owns those, and restores them itself).
    func save(thread: ChatThread, messages: [ChatMessage]) {
        let kept = messages.filter { !$0.isOptimistic }.suffix(Self.messageLimit)
        write(.object(["thread": thread.cacheJSON, "messages": .array(kept.map(\.cacheJSON))]), Self.threadFile(thread.id))
        prune()
    }

    func remove(_ threadId: String) {
        let url = dir.appendingPathComponent(Self.threadFile(threadId))
        Self.io.async { try? FileManager.default.removeItem(at: url) }
    }

    static func threadFile(_ id: String) -> String { "thread-" + safe(id) + ".json" }

    private static func safe(_ s: String) -> String {
        s.unicodeScalars.map { CharacterSet.alphanumerics.contains($0) || $0 == "-" ? String($0) : "_" }.joined()
    }

    private func prune() {
        let dir = dir
        Self.io.async {
            let fm = FileManager.default
            let urls = (try? fm.contentsOfDirectory(at: dir, includingPropertiesForKeys: [.contentModificationDateKey])) ?? []
            let threads = urls.filter { $0.lastPathComponent.hasPrefix("thread-") }
            guard threads.count > Self.threadLimit else { return }
            func modified(_ u: URL) -> Date { (try? u.resourceValues(forKeys: [.contentModificationDateKey]).contentModificationDate) ?? .distantPast }
            for u in threads.sorted(by: { modified($0) > modified($1) }).dropFirst(Self.threadLimit) {
                try? fm.removeItem(at: u)
            }
        }
    }

    private static let io = DispatchQueue(label: "me.yetone.alma.thread-cache", qos: .utility)

    private func read(_ name: String) -> JSONValue? {
        guard let data = try? Data(contentsOf: dir.appendingPathComponent(name)) else { return nil }
        return JSONValue.parse(data)
    }

    private func write(_ value: JSONValue, _ name: String) {
        let dir = dir
        Self.io.async {
            let data = value.encoded()
            try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
            try? data.write(to: dir.appendingPathComponent(name), options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
        }
    }
}

// The wire shape back out of the models, for the cache. Each model keeps
// the JSON it was read from; the fields the phone edits in place (streamed
// text, a rename, reactions) are written over it.

private let cacheISO = Date.ISO8601FormatStyle(includingFractionalSeconds: true)

extension ChatThread {
    var cacheJSON: JSONValue {
        var o = raw.object ?? [:]
        o["id"] = .string(id)
        o["title"] = .string(title)
        o["model"] = model.map(JSONValue.string) ?? .null
        o["reasoningEffort"] = reasoningEffort.map(JSONValue.string) ?? .null
        o["fastMode"] = fastMode.map(JSONValue.bool) ?? .null
        o["isFavorited"] = .bool(isFavorited)
        o["workspaceId"] = workspaceId.map(JSONValue.string) ?? .null
        // A turn that was running when the copy was taken is long over by
        // the time it is read back; the Mac says if one still is.
        o["isGenerating"] = .bool(false)
        return .object(o)
    }
}

extension Workspace {
    var cacheJSON: JSONValue {
        .object([
            "id": .string(id), "name": .string(name), "path": .string(path),
            "isTemporary": .bool(isTemporary), "isSession": .bool(isSession), "isWorktree": .bool(isWorktree),
            "parentWorkspaceId": parentWorkspaceId.map(JSONValue.string) ?? .null,
            "threadCount": .number(Double(threadCount)),
        ])
    }
}

extension Part {
    var cacheJSON: JSONValue {
        var o = raw.object ?? [:]
        switch kind {
        case .text, .reasoning: o["text"] = .string(text)
        case .tool:
            if input != .null { o["input"] = input }
            if output != .null { o["output"] = output }
            if let errorText { o["errorText"] = .string(errorText) }
            if let so = streamingOutput { o["streamingOutput"] = ["stdout": .string(so.stdout), "stderr": .string(so.stderr)] }
        default: break
        }
        // Whatever was still streaming stopped with the app.
        if let state { o["state"] = .string(state == "streaming" ? "done" : state) }
        if let reasoningDuration { o["reasoningDurationMs"] = .number(reasoningDuration * 1000) }
        return .object(o)
    }
}

extension ChatMessage {
    var cacheJSON: JSONValue {
        var meta = metadata.raw.object ?? [:]
        if let slotId = metadata.slotId { meta["slotId"] = .string(slotId) }
        meta["reactions"] = .array(metadata.reactions.map(\.json))
        return .object([
            "id": .string(id),
            "threadId": .string(threadId),
            "createdAt": .string(cacheISO.format(createdAt)),
            "message": ["role": .string(role.rawValue), "parts": .array(parts.map(\.cacheJSON))],
            "metadata": .object(meta),
        ])
    }
}
