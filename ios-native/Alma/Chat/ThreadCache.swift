import Foundation
import UIKit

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
        let dir = dir
        Self.io.async {
            let value: JSONValue = .object([
                "threads": .array(threads.map(\.cacheJSON)),
                "workspaces": .array(workspaces.map(\.cacheJSON)),
            ])
            let data = value.encoded()
            try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
            try? data.write(to: dir.appendingPathComponent("list.json"), options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
        }
    }

    // MARK: One conversation

    struct Conversation: Sendable {
        var thread: ChatThread
        var messages: [ChatMessage]
    }

    private final class CachedConversation: @unchecked Sendable {
        let value: Conversation
        init(_ value: Conversation) { self.value = value }
    }

    /// Bounded RAM hot cache so switching back to a recently opened or fetched
    /// conversation avoids synchronous disk reads and JSON parsing on the main
    /// thread. Auto-evicted by NSCache and cleared on memory warnings.
    nonisolated(unsafe) private static let memCache: NSCache<NSString, CachedConversation> = {
        let c = NSCache<NSString, CachedConversation>()
        c.countLimit = 24
        NotificationCenter.default.addObserver(
            forName: UIApplication.didReceiveMemoryWarningNotification,
            object: nil,
            queue: nil
        ) { _ in
            Self.memCache.removeAllObjects()
        }
        return c
    }()

    private static func memKey(dir: URL, file: String) -> String {
        "\(dir.path)/\(file)"
    }

    func conversation(_ threadId: String) -> Conversation? {
        let file = Self.threadFile(threadId)
        let key = Self.memKey(dir: dir, file: file)
        if let hit = Self.memCache.object(forKey: key as NSString) {
            return hit.value
        }
        guard let j = read(file), let t = j["thread"].flatMap(ChatThread.init) else { return nil }
        let messages = (j["messages"]?.array ?? []).compactMap(ChatMessage.init)
        let conv = Conversation(thread: t, messages: messages)
        Self.memCache.setObject(CachedConversation(conv), forKey: key as NSString)
        return conv
    }

    /// The copy if it is already in memory: never touches the disk, so a
    /// page opening on the main thread can ask. Reading and decoding the
    /// file put a few to tens of ms into the frame of the tap that opened
    /// the chat (postmortem/378).
    func cached(_ threadId: String) -> Conversation? {
        Self.memCache.object(forKey: Self.memKey(dir: dir, file: Self.threadFile(threadId)) as NSString)?.value
    }

    /// `cached`, else the copy read on the cache's own queue, in order with
    /// its writes.
    func load(_ threadId: String) async -> Conversation? {
        if let hit = cached(threadId) { return hit }
        let me = self
        return await withCheckedContinuation { cont in
            Self.io.async { cont.resume(returning: me.conversation(threadId)) }
        }
    }

    /// Reads these conversations into memory in the background, so
    /// opening one finds it in `cached`.
    func prewarm(_ threadIds: [String]) {
        let me = self
        for id in threadIds where cached(id) == nil {
            Self.io.async { _ = me.conversation(id) }
        }
    }

    /// The tail of the conversation; optimistic bubbles stay out (the
    /// outbox owns those, and restores them itself). JSON construction and
    /// disk I/O run off the main thread on `Self.io`.
    func save(thread: ChatThread, messages: [ChatMessage]) {
        let kept = Array(messages.filter { !$0.isOptimistic }.suffix(Self.messageLimit))
        let dir = dir
        let file = Self.threadFile(thread.id)
        let key = Self.memKey(dir: dir, file: file)
        Self.io.async {
            let threadJSON = thread.cacheJSON
            let messageJSONs = kept.map(\.cacheJSON)
            let value: JSONValue = .object(["thread": threadJSON, "messages": .array(messageJSONs)])
            let data = value.encoded()
            try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
            try? data.write(to: dir.appendingPathComponent(file), options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
            if let normalizedThread = ChatThread(threadJSON) {
                let normalizedMessages = messageJSONs.compactMap(ChatMessage.init)
                Self.memCache.setObject(
                    CachedConversation(Conversation(thread: normalizedThread, messages: normalizedMessages)),
                    forKey: key as NSString
                )
            }
        }
        prune()
    }

    func remove(_ threadId: String) {
        let file = Self.threadFile(threadId)
        let key = Self.memKey(dir: dir, file: file)
        Self.memCache.removeObject(forKey: key as NSString)
        let url = dir.appendingPathComponent(file)
        Self.io.async {
            Self.memCache.removeObject(forKey: key as NSString)
            try? FileManager.default.removeItem(at: url)
        }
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
                Self.memCache.removeObject(forKey: Self.memKey(dir: dir, file: u.lastPathComponent) as NSString)
                try? fm.removeItem(at: u)
            }
        }
    }

    private static let io = DispatchQueue(label: "me.yetone.alma.thread-cache", qos: .utility)

    private func read(_ name: String) -> JSONValue? {
        guard let data = try? Data(contentsOf: dir.appendingPathComponent(name)) else { return nil }
        return JSONValue.parse(data)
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
        if !metadata.reactions.isEmpty || meta["reactions"] != nil {
            meta["reactions"] = .array(metadata.reactions.map(\.json))
        }
        return .object([
            "id": .string(id),
            "threadId": .string(threadId),
            "createdAt": .string(cacheISO.format(createdAt)),
            "message": ["role": .string(role.rawValue), "parts": .array(parts.map(\.cacheJSON))],
            "metadata": .object(meta),
        ])
    }
}
