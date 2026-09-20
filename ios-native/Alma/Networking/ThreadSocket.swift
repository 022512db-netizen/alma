// The /ws/threads socket: every thread event for every thread, plus the
// three client frames (generate_response / steer_generation / stop_generation).
// Reconnects itself with a flat delay; consumers resync on `.connected`.

import Foundation

struct ThreadEvent: Sendable {
    let type: String
    let data: JSONValue
    let timestamp: Date

    init?(_ json: JSONValue) {
        guard let type = json["type"]?.string else { return nil }
        self.type = type
        data = json["data"] ?? .object([:])
        timestamp = Date.fromISO(json["timestamp"]?.string) ?? Date()
    }

    static func local(_ type: String, _ data: JSONValue = .object([:])) -> ThreadEvent {
        ThreadEvent(type: type, data: data, timestamp: Date())
    }

    private init(type: String, data: JSONValue, timestamp: Date) {
        self.type = type
        self.data = data
        self.timestamp = timestamp
    }

    var threadId: String? { data["threadId"]?.string ?? data["id"]?.string }
}

actor ThreadSocket {
    private let backend: any Backend
    private var socket: (any BackendSocket)?
    private var loop: Task<Void, Never>?
    private var stopped = false
    private var subscribers: [UUID: AsyncStream<ThreadEvent>.Continuation] = [:]
    private(set) var isConnected = false

    init(backend: any Backend) { self.backend = backend }

    func events() -> AsyncStream<ThreadEvent> {
        let id = UUID()
        let (stream, c) = AsyncStream<ThreadEvent>.makeStream(bufferingPolicy: .unbounded)
        subscribers[id] = c
        c.onTermination = { [weak self] _ in Task { await self?.unsubscribe(id) } }
        return stream
    }

    private func unsubscribe(_ id: UUID) { subscribers[id] = nil }

    private func publish(_ e: ThreadEvent) {
        for c in subscribers.values { c.yield(e) }
    }

    func start() {
        guard loop == nil else { return }
        stopped = false
        loop = Task { [weak self] in await self?.run() }
    }

    func stop() async {
        stopped = true
        loop?.cancel()
        loop = nil
        await socket?.close()
        socket = nil
        setConnected(false)
    }

    /// Tear down the current socket so the loop dials again immediately.
    func kick() async {
        await socket?.close()
    }

    private func setConnected(_ v: Bool) {
        guard isConnected != v else { return }
        isConnected = v
        publish(.local(v ? "sync_connected" : "sync_disconnected"))
    }

    private func run() async {
        var delay: Double = 1
        while !stopped && !Task.isCancelled {
            do {
                Log.socket.info("threads socket dialing")
                let s = try await backend.socket(path: "/ws/threads")
                socket = s
                setConnected(true)
                Log.socket.info("threads socket connected")
                delay = 1
                for await m in s.messages {
                    guard case .text(let text) = m, let json = JSONValue.parse(text), let e = ThreadEvent(json) else { continue }
                    publish(e)
                }
                Log.socket.info("threads socket ended")
                socket = nil
                setConnected(false)
            } catch {
                Log.socket.error("threads socket dial failed: \(error.localizedDescription, privacy: .public)")
                socket = nil
                setConnected(false)
            }
            guard !stopped else { return }
            Log.socket.info("threads socket redial in \(delay)s")
            try? await Task.sleep(for: .seconds(delay))
            delay = min(delay * 2, 8)
        }
    }

    private func send(_ type: String, _ data: JSONValue) async throws {
        guard let socket else {
            Log.socket.error("send \(type, privacy: .public) with no socket")
            throw RelayError.notConnected
        }
        let frame: JSONValue = ["type": .string(type), "data": data]
        try await socket.send(text: frame.text)
    }

    struct GenerateRequest: Sendable {
        var threadId: String
        var model: String?
        var text: String?
        var files: [(mediaType: String, dataURL: String, filename: String)] = []
        var optimisticId: String?
        var retryOfMessageId: String?
        var replaceMessageId: String?
        var reasoningEffort: String?
    }

    func generate(_ r: GenerateRequest) async throws {
        var data: [String: JSONValue] = ["threadId": .string(r.threadId), "tools": ["__auto__"], "enabledMCPServerIds": []]
        if let m = r.model { data["model"] = .string(m) }
        if let text = r.text {
            var parts: [JSONValue] = r.files.map { ["type": "file", "mediaType": .string($0.mediaType), "url": .string($0.dataURL), "filename": .string($0.filename)] }
            parts.append(["type": "text", "text": .string(text)])
            data["userMessage"] = ["role": "user", "parts": .array(parts)]
        } else {
            data["userMessage"] = .null
        }
        data["retryOfMessageId"] = r.retryOfMessageId.map(JSONValue.string) ?? .null
        data["replaceMessageId"] = r.replaceMessageId.map(JSONValue.string) ?? .null
        if let e = r.reasoningEffort { data["reasoningEffort"] = .string(e) }
        var meta: [String: JSONValue] = ["sentAtTimeZone": .string(TimeZone.current.identifier)]
        if let o = r.optimisticId, r.replaceMessageId == nil { meta["optimisticId"] = .string(o) }
        data["userMessageMetadata"] = .object(meta)
        data["fromQuickChat"] = false
        try await send("generate_response", .object(data))
    }

    func stopGeneration(threadId: String) async throws {
        try await send("stop_generation", ["threadId": .string(threadId)])
    }
}
