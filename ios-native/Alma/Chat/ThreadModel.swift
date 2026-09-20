// Per-thread live state: the message list, the streaming accumulators and
// the ledger that keeps snapshots from clobbering live writes.

import Foundation
import Observation

@MainActor
@Observable
final class ThreadModel {
    /// The server id. A draft starts out with its client-side draft id
    /// and takes the real one once the row exists.
    private(set) var threadId: String
    /// Set when this chat was opened before the server row existed.
    let draftId: String?
    /// The project a draft is created under, if any.
    private let draftWorkspaceId: String?
    private unowned let app: AppModel

    private(set) var thread: ChatThread?
    /// Files and changes panel state; lives with the thread so it keeps
    /// its place between opens.
    let workspace: WorkspaceModel
    private(set) var messages: [ChatMessage] = []
    private(set) var isGenerating = false
    private(set) var loaded = false
    private(set) var loadError: String?
    private(set) var lastError: String?
    /// Bumped once per applied delta batch; views observing it re-render cheaply.
    private(set) var streamTick = 0
    /// Bumped when a reply stops streaming, so the view can settle the
    /// conversation against the composer once the final render is in.
    private(set) var turnEndTick = 0
    /// Bumped when the user sends: the list follows their own message.
    private(set) var sendTick = 0
    /// A user message being rewritten in the composer; sending replaces it
    /// as a new version and regenerates everything after it.
    struct EditTarget: Equatable { let id: String; let text: String }
    private(set) var editing: EditTarget?

    private var ledger = ThreadLedger()
    private var accumulators: [String: DeltaAccumulator] = [:]
    private var earlyDeltas: [String: [MessageDelta]] = [:]
    private var activePath: [String] = []
    private var loadTask: Task<Void, Never>?
    private var creation: Task<Bool, Never>?

    init(threadId: String, app: AppModel) {
        self.threadId = threadId
        self.draftId = nil
        self.draftWorkspaceId = nil
        self.app = app
        workspace = WorkspaceModel(threadId: threadId, app: app)
        if let t = app.threads.first(where: { $0.id == threadId }) {
            thread = t
            isGenerating = t.isGenerating
        }
        load()
    }

    /// A new chat opens instantly: the page is empty and ready to type
    /// into while the server row is created behind it. Sending waits for
    /// that row, and nothing else needs it.
    init(draft draftId: String, workspaceId: String?, app: AppModel) {
        self.threadId = draftId
        self.draftId = draftId
        self.draftWorkspaceId = workspaceId
        self.app = app
        workspace = WorkspaceModel(threadId: draftId, app: app)
        loaded = true
        creation = Task { [weak self] in await self?.createOnServer() ?? false }
    }

    private func createOnServer() async -> Bool {
        do {
            let t = try await app.createThread(title: ChatThread.untitled, workspaceId: draftWorkspaceId)
            thread = t
            threadId = t.id
            activePath = t.activePath
            workspace.rebind(threadId: t.id)
            app.adoptDraft(self, as: t.id)
            lastError = nil
            return true
        } catch {
            lastError = error.localizedDescription
            return false
        }
    }

    /// True once the server row exists; a failed creation is retried here.
    private func ensureCreated() async -> Bool {
        guard draftId != nil, thread == nil else { return true }
        if let creation, await creation.value { return true }
        let task = Task { await createOnServer() }
        creation = task
        return await task.value
    }

    var title: String { thread?.title ?? "" }

    func load() {
        loadTask?.cancel()
        loadTask = Task { await fetch() }
    }

    func resync() { load() }

    private func fetch() async {
        guard let api = app.api else { return }
        let requestedAt = Date()
        do {
            let (t, snapshot) = try await api.thread(threadId)
            guard !Task.isCancelled else { return }
            thread = t
            isGenerating = t.isGenerating || app.generatingIds.contains(threadId)
            let (merged, _) = ledger.reconcile(prev: loaded ? messages : nil, snapshot: snapshot, requestedAt: requestedAt)
            messages = merged
            activePath = t.activePath
            for m in merged where accumulators[m.id] != nil {
                accumulators[m.id]?.reconcile(snapshot: m, authoritative: true)
            }
            loaded = true
            loadError = nil
        } catch {
            Log.chat.error("fetch \(self.threadId, privacy: .public) failed: \(error.localizedDescription, privacy: .public)")
            if !loaded { loadError = error.localizedDescription }
        }
    }

    // MARK: Sending

    func send(text: String, files: [(mediaType: String, dataURL: String, filename: String)]) async {
        let t0 = Date()
        let replacing = editing?.id
        editing = nil
        // The bubble lands the moment the reader sends, before the server
        // row exists or the frame is on the wire: a slow tunnel must never
        // make a sent message look lost (the composer has already cleared).
        // An edit lands as a sibling of the old message: the server's
        // message_added truncates the old tail through the ledger, so no
        // optimistic row is needed (and one would double up the slot).
        let optimisticId = replacing == nil ? "optimistic-\(Int(Date().timeIntervalSince1970 * 1000))" : nil
        if let optimisticId {
            ledger.merge(ChatMessage(optimisticId: optimisticId, threadId: threadId, text: text, files: files), into: &messages)
        }
        isGenerating = true
        lastError = nil
        sendTick &+= 1
        guard await ensureCreated() else {
            Log.chat.error("send: thread creation failed after \(Date().timeIntervalSince(t0))s: \(self.lastError ?? "", privacy: .public)")
            // The row stays so Retry can resend it.
            pendingDraftSend = optimisticId.map { PendingSend(optimisticId: $0, text: text, files: files) }
            isGenerating = false
            return
        }
        Log.chat.info("send: thread ready after \(Date().timeIntervalSince(t0))s")
        guard let socket = app.socket else {
            if let optimisticId { messages.removeAll { $0.id == optimisticId } }
            isGenerating = false
            lastError = "Not connected"
            return
        }
        let model = thread?.model ?? app.selectedModel
        let effort = app.models.first(where: { $0.id == model })?.reasoning == true ? app.reasoningEffort : nil
        do {
            try await socket.generate(.init(threadId: threadId, model: model, text: text, files: files, optimisticId: optimisticId, replaceMessageId: replacing, reasoningEffort: effort))
            Log.chat.info("send: generate_response sent after \(Date().timeIntervalSince(t0))s")
        } catch {
            Log.chat.error("send: generate_response failed after \(Date().timeIntervalSince(t0))s: \(error.localizedDescription, privacy: .public)")
            if let optimisticId { messages.removeAll { $0.id == optimisticId } }
            isGenerating = false
            lastError = error.localizedDescription
        }
    }

    /// A message sent into a draft whose server row could not be created;
    /// Retry sends it again instead of only recreating the row.
    private struct PendingSend {
        let optimisticId: String
        let text: String
        let files: [(mediaType: String, dataURL: String, filename: String)]
    }
    private var pendingDraftSend: PendingSend?

    func retry(assistantMessageId: String) async {
        guard let socket = app.socket else { return }
        isGenerating = true
        lastError = nil
        try? await socket.generate(.init(threadId: threadId, model: thread?.model ?? app.selectedModel, text: nil, retryOfMessageId: assistantMessageId))
    }

    /// Regenerate the reply to a user message: its next assistant turn on
    /// the visible path, or a fresh one if it has none yet.
    func retry(afterUserMessageId id: String) async {
        guard let i = messages.firstIndex(where: { $0.id == id }) else { return }
        if let next = messages[(i + 1)...].first(where: { $0.role == .assistant && !$0.isOptimistic }) {
            await retry(assistantMessageId: next.id)
        } else {
            await retryLast()
        }
    }

    func retryLast() async {
        lastError = nil
        if let p = pendingDraftSend {
            pendingDraftSend = nil
            messages.removeAll { $0.id == p.optimisticId }
            await send(text: p.text, files: p.files)
            return
        }
        if draftId != nil, thread == nil { _ = await ensureCreated(); return }
        if let last = messages.last(where: { $0.role == .assistant && !$0.isOptimistic }) { await retry(assistantMessageId: last.id) }
    }

    // MARK: Versions

    func beginEdit(_ m: ChatMessage) {
        editing = EditTarget(id: m.id, text: m.plainText)
    }

    func cancelEdit() { editing = nil }

    /// Step to a sibling version (retry or edit) of a message. The server
    /// swaps the tail of the active path and the refetch settles the list
    /// through the ledger, so live writes are never clobbered.
    func switchVersion(_ messageId: String, direction: String) async {
        guard let api = app.api else { return }
        do {
            activePath = try await api.switchVersion(messageId: messageId, direction: direction)
            await fetch()
        } catch {
            lastError = error.localizedDescription
        }
    }

    func stop() async {
        guard let socket = app.socket else { return }
        try? await socket.stopGeneration(threadId: threadId)
    }

    // MARK: Events

    func handle(_ e: ThreadEvent) {
        switch e.type {
        case "thread_generating":
            let on = e.data["isGenerating"]?.bool ?? false
            let reason = e.data["reason"]?.string
            isGenerating = on
            if !on && reason != "reset" {
                for id in accumulators.keys { finalizeStreaming(id) }
                turnEndTick &+= 1
            }
        case "message_added":
            guard let m = ChatMessage(e.data) else { break }
            ledger.markLiveWrite(m.id)
            if !activePath.contains(m.id) { activePath.append(m.id) }
            ledger.merge(m, into: &messages)
            if m.role == .assistant {
                var acc = DeltaAccumulator(message: m)
                if let early = earlyDeltas.removeValue(forKey: m.id) { _ = acc.apply(early) }
                accumulators[m.id] = acc
                replace(acc.message)
            }
        case "message_delta":
            guard let id = e.data["messageId"]?.string else { break }
            let deltas = (e.data["deltas"]?.array ?? []).compactMap(MessageDelta.init)
            guard !deltas.isEmpty else { break }
            ledger.markLiveWrite(id)
            if accumulators[id] == nil {
                if let existing = messages.first(where: { $0.id == id }) {
                    accumulators[id] = DeltaAccumulator(message: existing)
                } else {
                    earlyDeltas[id, default: []].append(contentsOf: deltas)
                    break
                }
            }
            if accumulators[id]!.apply(deltas) {
                replace(accumulators[id]!.message)
                streamTick &+= 1
            }
        case "message_updated", "message_sync", "message_streaming":
            guard let m = ChatMessage(e.data) else { break }
            ledger.markLiveWrite(m.id)
            if accumulators[m.id] != nil {
                accumulators[m.id]!.reconcile(snapshot: m, authoritative: e.type == "message_sync")
                replace(accumulators[m.id]!.message)
            } else {
                ledger.merge(m, into: &messages)
            }
        case "message_deleted":
            guard let id = e.data["id"]?.string else { break }
            ledger.addTombstone(id)
            messages.removeAll { $0.id == id }
            accumulators[id] = nil
        case "message_rollback":
            if e.data["mode"]?.string == "files-and-messages" {
                for id in e.data["deletedMessageIds"]?.array?.compactMap(\.string) ?? [] {
                    ledger.addTombstone(id)
                    messages.removeAll { $0.id == id }
                    accumulators[id] = nil
                }
            }
        case "thread_updated":
            if let t = ChatThread(e.data) {
                thread = t
                let live = Set(messages.map(\.id))
                activePath = t.activePath + activePath.filter { !t.activePath.contains($0) && live.contains($0) }
            }
        case "generation_error":
            lastError = e.data["error"]?.string
            isGenerating = false
        case "generation_completed":
            if let id = e.data["assistantMessageId"]?.string { finalizeStreaming(id) }
            turnEndTick &+= 1
        case "title_generated":
            if let title = e.data["title"]?.string { thread?.title = title }
        default:
            break
        }
    }

    private func finalizeStreaming(_ id: String) {
        guard var acc = accumulators[id] else { return }
        var m = acc.message
        for i in m.parts.indices where m.parts[i].state == "streaming" { m.parts[i].state = "done" }
        acc = DeltaAccumulator(message: m)
        accumulators[id] = nil
        replace(m)
    }

    private func replace(_ m: ChatMessage) {
        if let i = messages.firstIndex(where: { $0.id == m.id }) {
            var mm = m
            if mm.metadata.slotId == nil { mm.metadata.slotId = messages[i].metadata.slotId }
            messages[i] = mm
        } else {
            ledger.merge(m, into: &messages)
        }
    }
}
