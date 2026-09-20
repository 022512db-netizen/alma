// Per-thread live state: the message list, the streaming accumulators and
// the ledger that keeps snapshots from clobbering live writes.

import Foundation
import Observation

@MainActor
@Observable
final class ThreadModel {
    let threadId: String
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

    private var ledger = ThreadLedger()
    private var accumulators: [String: DeltaAccumulator] = [:]
    private var earlyDeltas: [String: [MessageDelta]] = [:]
    private var activePath: [String] = []
    private var loadTask: Task<Void, Never>?

    init(threadId: String, app: AppModel) {
        self.threadId = threadId
        self.app = app
        workspace = WorkspaceModel(threadId: threadId, app: app)
        if let t = app.threads.first(where: { $0.id == threadId }) {
            thread = t
            isGenerating = t.isGenerating
        }
        load()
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
            if !loaded { loadError = error.localizedDescription }
        }
    }

    // MARK: Sending

    func send(text: String, images: [(mediaType: String, dataURL: String, filename: String)]) async {
        guard let socket = app.socket else { lastError = "Not connected"; return }
        let optimisticId = "optimistic-\(Int(Date().timeIntervalSince1970 * 1000))"
        let optimistic = ChatMessage(optimisticId: optimisticId, threadId: threadId, text: text, images: images)
        ledger.merge(optimistic, into: &messages)
        isGenerating = true
        lastError = nil
        let model = thread?.model ?? app.selectedModel
        let effort = app.models.first(where: { $0.id == model })?.reasoning == true ? app.reasoningEffort : nil
        do {
            try await socket.generate(.init(threadId: threadId, model: model, text: text, images: images, optimisticId: optimisticId, reasoningEffort: effort))
        } catch {
            messages.removeAll { $0.id == optimisticId }
            isGenerating = false
            lastError = error.localizedDescription
        }
    }

    func retry(assistantMessageId: String) async {
        guard let socket = app.socket else { return }
        isGenerating = true
        try? await socket.generate(.init(threadId: threadId, model: thread?.model ?? app.selectedModel, text: nil, retryOfMessageId: assistantMessageId))
    }

    func retryLast() async {
        lastError = nil
        if let last = messages.last(where: { $0.role == .assistant && !$0.isOptimistic }) { await retry(assistantMessageId: last.id) }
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
