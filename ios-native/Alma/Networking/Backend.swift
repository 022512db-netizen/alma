// The phone talks to exactly one Alma backend at a time. Direct = a URL the
// phone can reach (LAN / dev), Relay = the E2E tunnel. Both hide behind
// this protocol so the rest of the app never knows which.

import Foundation

struct HTTPResponse: Sendable {
    let status: Int
    let headers: [String: String]
    let body: Data

    var json: JSONValue? { JSONValue.parse(body) }
    var isOK: Bool { (200..<300).contains(status) }
}

protocol BackendSocket: AnyObject, Sendable {
    var messages: AsyncStream<SocketMessage> { get }
    func send(text: String) async throws
    func close() async
}

protocol Backend: AnyObject, Sendable {
    var displayName: String { get }
    var isEncrypted: Bool { get }
    func request(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> HTTPResponse
    func stream(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> (RelayResponseHead, AsyncThrowingStream<Data, Error>)
    func socket(path: String) async throws -> any BackendSocket
    func shutdown() async
}

extension Backend {
    func get(_ path: String) async throws -> HTTPResponse { try await request("GET", path, headers: [:], body: nil) }
    func post(_ path: String, json: JSONValue) async throws -> HTTPResponse {
        try await request("POST", path, headers: ["content-type": "application/json"], body: json.encoded())
    }
    func put(_ path: String, json: JSONValue) async throws -> HTTPResponse {
        try await request("PUT", path, headers: ["content-type": "application/json"], body: json.encoded())
    }
    func delete(_ path: String) async throws -> HTTPResponse { try await request("DELETE", path, headers: [:], body: nil) }
}

// MARK: - Direct

final class DirectBackend: Backend, @unchecked Sendable {
    let base: URL
    let identity: BackendIdentity?
    private let session: URLSession
    /// A task started on an invalidated session raises an Objective-C
    /// exception Swift cannot catch, and the app aborts. Switching computers
    /// shuts this backend down while work that captured it (a Live
    /// Activity's DELETE when it is dismissed, a poll mid-flight) can still
    /// call in, so: once closed, calls throw `cancelled`; the session is
    /// invalidated only when no call is between the check and its task.
    private let gate = NSLock()
    private var closed = false
    private var inFlight = 0
    var displayName: String { base.host ?? base.absoluteString }
    var isEncrypted: Bool { base.scheme == "https" }

    init(base: URL, identity: BackendIdentity? = nil) {
        self.identity = identity
        var comps = URLComponents(url: base, resolvingAgainstBaseURL: false)!
        comps.path = comps.path.replacingOccurrences(of: "/+$", with: "", options: .regularExpression)
        self.base = comps.url ?? base
        let cfg = URLSessionConfiguration.default
        cfg.timeoutIntervalForRequest = 30
        cfg.timeoutIntervalForResource = 600
        cfg.waitsForConnectivity = false
        session = URLSession(configuration: cfg)
    }

    private func makeRequest(_ method: String, _ path: String, headers: [String: String], body: Data?) -> URLRequest {
        var req = URLRequest(url: URL(string: base.absoluteString + path)!)
        req.httpMethod = method
        for (k, v) in identity?.headers(headers) ?? headers { req.setValue(v, forHTTPHeaderField: k) }
        req.httpBody = body
        return req
    }

    func request(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> HTTPResponse {
        try enter()
        defer { leave() }
        let (data, resp) = try await session.data(for: makeRequest(method, path, headers: headers, body: body))
        let http = resp as? HTTPURLResponse
        var h: [String: String] = [:]
        for (k, v) in http?.allHeaderFields ?? [:] { h[String(describing: k).lowercased()] = String(describing: v) }
        let response = HTTPResponse(status: http?.statusCode ?? 0, headers: h, body: data)
        identity?.inspect(response)
        return response
    }

    func stream(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> (RelayResponseHead, AsyncThrowingStream<Data, Error>) {
        try enter()
        defer { leave() }
        let (bytes, resp) = try await session.bytes(for: makeRequest(method, path, headers: headers, body: body))
        let http = resp as? HTTPURLResponse
        var h: [String: String] = [:]
        for (k, v) in http?.allHeaderFields ?? [:] { h[String(describing: k).lowercased()] = String(describing: v) }
        let head = RelayResponseHead(status: http?.statusCode ?? 0, headers: h)
        let stream = AsyncThrowingStream<Data, Error> { continuation in
            let task = Task {
                do {
                    var buf = Data()
                    for try await b in bytes {
                        buf.append(b)
                        if buf.count >= 4096 { continuation.yield(buf); buf = Data() }
                    }
                    if !buf.isEmpty { continuation.yield(buf) }
                    continuation.finish()
                } catch {
                    continuation.finish(throwing: error)
                }
            }
            continuation.onTermination = { _ in task.cancel() }
        }
        return (head, stream)
    }

    func socket(path: String) async throws -> any BackendSocket {
        var comps = URLComponents(url: base, resolvingAgainstBaseURL: false)!
        comps.scheme = comps.scheme == "https" ? "wss" : "ws"
        // Appended as text so a `?query` in the path stays a query.
        try enter()
        defer { leave() }
        let task = session.webSocketTask(with: URL(string: comps.url!.absoluteString + path)!)
        task.maximumMessageSize = 64 * 1024 * 1024
        task.resume()
        return DirectSocket(task: task)
    }

    func shutdown() async {
        let now = gate.withLock {
            guard !closed else { return false }
            closed = true
            return inFlight == 0
        }
        if now {
            session.invalidateAndCancel()
        } else {
            // The last call to leave invalidates; cancel what is running so it leaves soon.
            for task in await session.allTasks { task.cancel() }
        }
    }

    private func enter() throws {
        try gate.withLock {
            if closed { throw URLError(.cancelled) }
            inFlight += 1
        }
    }

    private func leave() {
        let last = gate.withLock {
            inFlight -= 1
            return closed && inFlight == 0
        }
        if last { session.invalidateAndCancel() }
    }
}

final class DirectSocket: BackendSocket, @unchecked Sendable {
    let messages: AsyncStream<SocketMessage>
    private let task: URLSessionWebSocketTask
    private let loop: Task<Void, Never>

    init(task: URLSessionWebSocketTask) {
        self.task = task
        let (stream, continuation) = AsyncStream<SocketMessage>.makeStream(bufferingPolicy: .unbounded)
        messages = stream
        loop = Task {
            while !Task.isCancelled {
                do {
                    switch try await task.receive() {
                    case .string(let s): continuation.yield(.text(s))
                    case .data(let d): continuation.yield(.data(d))
                    @unknown default: break
                    }
                } catch {
                    break
                }
            }
            continuation.finish()
        }
    }

    func send(text: String) async throws { try await task.send(.string(text)) }
    func close() async {
        loop.cancel()
        task.cancel(with: .normalClosure, reason: nil)
    }
}

// MARK: - Relay

final class RelayBackend: Backend, @unchecked Sendable {
    let tunnel: RelayTunnel
    let host: String
    let identity: BackendIdentity?
    var displayName: String { host }
    var isEncrypted: Bool { true }

    init(origin: URL, code: String, identity: BackendIdentity? = nil) {
        self.identity = identity
        tunnel = RelayTunnel(origin: origin, code: code)
        host = origin.host ?? origin.absoluteString
    }

    func request(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> HTTPResponse {
        let (head, stream) = try await tunnel.request(method: method, path: path, headers: identity?.headers(headers) ?? headers, body: body)
        let response = HTTPResponse(status: head.status, headers: head.headers, body: try await Self.readBody(stream))
        identity?.inspect(response)
        return response
    }

    /// The whole body, or CancellationError. A stream read by a cancelled
    /// task just ends, so the body used to come back cut short (often empty)
    /// as if it were complete: a thread load superseded by a newer one then
    /// failed with "Bad thread payload" instead of quietly giving way.
    static func readBody(_ stream: AsyncThrowingStream<Data, Error>) async throws -> Data {
        var data = Data()
        for try await chunk in stream { data.append(chunk) }
        try Task.checkCancellation()
        return data
    }

    func stream(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> (RelayResponseHead, AsyncThrowingStream<Data, Error>) {
        try await tunnel.request(method: method, path: path, headers: identity?.headers(headers) ?? headers, body: body)
    }

    func socket(path: String) async throws -> any BackendSocket {
        try await tunnel.openSocket(path: path)
    }

    func shutdown() async { await tunnel.close() }
}

extension TunneledSocket: BackendSocket {
    func close() async { await close(code: 1000, reason: "") }
}
