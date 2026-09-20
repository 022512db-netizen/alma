// The E2E tunnel: one WebSocket to the relay, a three-message handshake,
// then AEAD-sealed JSON frames that multiplex HTTP requests and WebSockets
// to the Mac's local Alma server. Port of src/lib/relayE2E/{session,client}.ts.

import CryptoKit
import Foundation

enum TunnelState: Sendable, Equatable {
    case idle, connecting, ready, closed(String)
}

struct RelayResponseHead: Sendable {
    let status: Int
    let headers: [String: String]
}

/// A WebSocket carried inside the tunnel.
final class TunneledSocket: Sendable {
    let id: String
    let messages: AsyncStream<SocketMessage>
    private let continuation: AsyncStream<SocketMessage>.Continuation
    private let tunnel: RelayTunnel

    init(id: String, tunnel: RelayTunnel) {
        self.id = id
        self.tunnel = tunnel
        (messages, continuation) = AsyncStream.makeStream(bufferingPolicy: .unbounded)
    }

    func send(text: String) async throws { try await tunnel.sendFrame(["t": "wmsg", "id": id, "s": text]) }
    func send(data: Data) async throws { try await tunnel.sendFrame(["t": "wmsg", "id": id, "b": Base64URL.encode(data)]) }
    func close(code: Int = 1000, reason: String = "") async {
        try? await tunnel.sendFrame(["t": "wclose", "id": id, "code": code, "reason": reason])
        await tunnel.forgetSocket(id)
        continuation.finish()
    }

    // Called by the tunnel.
    func _deliver(_ message: SocketMessage) { continuation.yield(message) }
    func _finish() { continuation.finish() }
}

enum SocketMessage: Sendable {
    case text(String)
    case data(Data)
}

actor RelayTunnel {
    private let origin: URL
    private let code: String
    private var task: URLSessionWebSocketTask?
    private var session: URLSession?
    private var receiveLoop: Task<Void, Never>?
    private var epoch = 0

    private(set) var state: TunnelState = .idle
    private var readyWaiters: [CheckedContinuation<Void, Error>] = []
    private var stateObservers: [UUID: @Sendable (TunnelState) -> Void] = [:]

    // Handshake
    private var ephemeral: P256.KeyAgreement.PrivateKey?
    private var myNonce = Data()
    private var keys: RelayCrypto.SessionKeys?
    private var sendStream: AeadStream?
    private var recvStream: AeadStream?

    // Multiplexing
    private var counter = 0
    private var httpCalls: [String: HTTPCall] = [:]
    private var sockets: [String: TunneledSocket] = [:]
    private var pendingOpens: [String: CheckedContinuation<Void, Error>] = [:]

    private struct HTTPCall {
        var head: CheckedContinuation<RelayResponseHead, Error>?
        let body: AsyncThrowingStream<Data, Error>.Continuation
    }

    init(origin: URL, code: String) {
        self.origin = origin
        self.code = code
    }

    // MARK: State

    func observeState(_ handler: @escaping @Sendable (TunnelState) -> Void) -> UUID {
        let id = UUID()
        stateObservers[id] = handler
        handler(state)
        return id
    }

    func removeObserver(_ id: UUID) { stateObservers[id] = nil }

    private func setState(_ s: TunnelState) {
        state = s
        for h in stateObservers.values { h(s) }
        if case .ready = s {
            let waiters = readyWaiters
            readyWaiters = []
            waiters.forEach { $0.resume() }
        }
    }

    // MARK: Connect

    func connect() async throws {
        switch state {
        case .ready: return
        case .connecting: return try await waitReady()
        case .idle, .closed: break
        }
        epoch += 1
        let myEpoch = epoch
        setState(.connecting)

        let token = RelayCrypto.routingToken(code: code)
        var comps = URLComponents(url: origin, resolvingAgainstBaseURL: false)!
        comps.scheme = comps.scheme == "http" ? "ws" : "wss"
        comps.path = "/c/\(token)/__alma_e2e__"
        comps.query = nil
        guard let url = comps.url else { throw RelayError.invalidPairing }

        let config = URLSessionConfiguration.default
        config.waitsForConnectivity = false
        config.timeoutIntervalForRequest = 20
        let session = URLSession(configuration: config)
        let task = session.webSocketTask(with: url)
        task.maximumMessageSize = 64 * 1024 * 1024
        self.session = session
        self.task = task
        task.resume()

        // First frame on the wire is our handshake hello.
        let eph = P256.KeyAgreement.PrivateKey()
        ephemeral = eph
        myNonce = RelayCrypto.randomNonce16()
        let hi: [String: Any] = ["t": "hi", "epk": Base64URL.encode(eph.publicKey.x963Representation), "n": Base64URL.encode(myNonce)]
        do {
            try await task.send(.string(Self.json(hi)))
        } catch {
            fail("Failed to open relay tunnel: \(error.localizedDescription)")
            throw RelayError.closed(error.localizedDescription)
        }

        receiveLoop = Task { [weak self] in
            guard let self else { return }
            while !Task.isCancelled {
                do {
                    let message = try await task.receive()
                    guard await self.epoch == myEpoch else { return }
                    await self.handle(message)
                } catch {
                    guard await self.epoch == myEpoch else { return }
                    await self.fail("Relay tunnel closed")
                    return
                }
            }
        }

        // 20 s handshake timeout.
        Task { [weak self] in
            try? await Task.sleep(for: .seconds(20))
            guard let self else { return }
            await self.timeoutIfStillConnecting(epoch: myEpoch)
        }

        try await waitReady()
    }

    private func timeoutIfStillConnecting(epoch e: Int) {
        guard e == epoch, case .connecting = state else { return }
        fail("Encrypted relay connection timed out")
    }

    private func waitReady() async throws {
        if case .ready = state { return }
        if case .closed(let reason) = state { throw RelayError.closed(reason) }
        try await withCheckedThrowingContinuation { (c: CheckedContinuation<Void, Error>) in
            readyWaiters.append(c)
        }
    }

    func close() {
        teardown(reason: "Client disconnected")
    }

    private func fail(_ reason: String) {
        teardown(reason: reason)
    }

    private func teardown(reason: String) {
        epoch += 1
        receiveLoop?.cancel()
        receiveLoop = nil
        task?.cancel(with: .normalClosure, reason: nil)
        task = nil
        session?.invalidateAndCancel()
        session = nil
        sendStream = nil
        recvStream = nil
        keys = nil
        ephemeral = nil
        let waiters = readyWaiters
        readyWaiters = []
        waiters.forEach { $0.resume(throwing: RelayError.closed(reason)) }
        for (_, call) in httpCalls {
            call.head?.resume(throwing: RelayError.closed(reason))
            call.body.finish(throwing: RelayError.closed(reason))
        }
        httpCalls = [:]
        for (_, c) in pendingOpens { c.resume(throwing: RelayError.closed(reason)) }
        pendingOpens = [:]
        for (_, s) in sockets { s._finish() }
        sockets = [:]
        setState(.closed(reason))
    }

    // MARK: Inbound

    private func handle(_ message: URLSessionWebSocketTask.Message) {
        switch message {
        case .string(let text):
            handleHandshake(text)
        case .data(let data):
            guard var stream = recvStream else { return } // stray data before ready
            do {
                let plaintext = try stream.open(data)
                recvStream = stream
                if let obj = try JSONSerialization.jsonObject(with: plaintext) as? [String: Any] {
                    dispatch(obj)
                }
            } catch {
                fail("E2E session failed: \(error.localizedDescription)")
            }
        @unknown default:
            break
        }
    }

    private func handleHandshake(_ text: String) {
        guard let obj = try? JSONSerialization.jsonObject(with: Data(text.utf8)) as? [String: Any],
              let t = obj["t"] as? String else { return }
        switch t {
        case "hi":
            guard case .connecting = state, keys == nil, let eph = ephemeral,
                  let epk = (obj["epk"] as? String).flatMap(Base64URL.decode),
                  let n = (obj["n"] as? String).flatMap(Base64URL.decode),
                  let cr = (obj["cr"] as? String).flatMap(Base64URL.decode) else {
                fail("Malformed handshake")
                return
            }
            do {
                let k = try RelayCrypto.deriveSessionKeys(
                    privateKey: eph,
                    peerPublicKeyRaw: epk,
                    code: code,
                    initiatorPublicKeyRaw: eph.publicKey.x963Representation,
                    responderPublicKeyRaw: epk,
                    initiatorNonce: myNonce,
                    responderNonce: n
                )
                guard RelayCrypto.timingSafeEqual(cr, k.confirmResponder) else {
                    let t = task
                    Task { try? await t?.send(.string(Self.json(["t": "err", "message": "auth-failed"]))) }
                    fail("Handshake authentication failed (wrong code or man-in-the-middle)")
                    return
                }
                keys = k
                sendStream = AeadStream(key: k.c2s)
                recvStream = AeadStream(key: k.s2c)
                let ok = Self.json(["t": "ok", "ci": Base64URL.encode(k.confirmInitiator)])
                let t = task
                Task { [weak self] in
                    do {
                        try await t?.send(.string(ok))
                        await self?.markReady()
                    } catch {
                        await self?.fail("Relay tunnel closed")
                    }
                }
            } catch {
                fail("Handshake failed: \(error.localizedDescription)")
            }
        case "err":
            fail("Peer rejected handshake: \(obj["message"] as? String ?? "unknown")")
        default:
            break
        }
    }

    private func markReady() {
        guard case .connecting = state else { return }
        setState(.ready)
    }

    private func dispatch(_ frame: [String: Any]) {
        guard let t = frame["t"] as? String, let id = frame["id"].map({ String(describing: $0) }) else { return }
        switch t {
        case "hres":
            guard var call = httpCalls[id] else { return }
            let status = (frame["status"] as? Int) ?? 200
            var headers: [String: String] = [:]
            if let h = frame["headers"] as? [String: Any] {
                for (k, v) in h { headers[k.lowercased()] = String(describing: v) }
            }
            call.head?.resume(returning: RelayResponseHead(status: status, headers: headers))
            call.head = nil
            httpCalls[id] = call
        case "hchunk":
            guard let call = httpCalls[id], let b = frame["b"] as? String, let bytes = Base64URL.decode(b) else { return }
            call.body.yield(bytes)
        case "hend":
            guard let call = httpCalls.removeValue(forKey: id) else { return }
            call.head?.resume(throwing: RelayError.upstream("Upstream ended before response head"))
            call.body.finish()
        case "herr":
            guard let call = httpCalls.removeValue(forKey: id) else { return }
            let msg = frame["message"] as? String ?? "Upstream error"
            call.head?.resume(throwing: RelayError.upstream(msg))
            call.body.finish(throwing: RelayError.upstream(msg))
        case "wopened":
            pendingOpens.removeValue(forKey: id)?.resume()
        case "werr":
            let msg = frame["message"] as? String ?? "Desktop could not open the socket"
            pendingOpens.removeValue(forKey: id)?.resume(throwing: RelayError.upstream(msg))
            sockets.removeValue(forKey: id)?._finish()
        case "wmsg":
            guard let s = sockets[id] else { return }
            if let text = frame["s"] as? String { s._deliver(.text(text)) }
            else if let b = frame["b"] as? String, let bytes = Base64URL.decode(b) { s._deliver(.data(bytes)) }
        case "wclose":
            pendingOpens.removeValue(forKey: id)?.resume(throwing: RelayError.closed("Socket closed"))
            sockets.removeValue(forKey: id)?._finish()
        default:
            break
        }
    }

    // MARK: Outbound

    func sendFrame(_ obj: [String: Any]) async throws {
        try await sendEncoded(Data(Self.json(obj).utf8))
    }

    func sendEncoded(_ plaintext: Data) async throws {
        guard case .ready = state, var stream = sendStream, let task else { throw RelayError.notConnected }
        let sealed = try stream.seal(plaintext)
        sendStream = stream
        try await task.send(.data(sealed))
    }

    private static func json(_ obj: [String: Any]) -> String {
        let data = (try? JSONSerialization.data(withJSONObject: obj, options: [.withoutEscapingSlashes])) ?? Data("{}".utf8)
        return String(decoding: data, as: UTF8.self)
    }

    // MARK: HTTP

    /// Send an HTTP request through the tunnel. The body stream yields chunks
    /// as the Mac produces them, which is what keeps SSE/streaming alive.
    func request(method: String, path: String, headers: [String: String], body: Data?) async throws -> (RelayResponseHead, AsyncThrowingStream<Data, Error>) {
        try await connect()
        counter += 1
        let id = "h\(counter)"
        let (stream, continuation) = AsyncThrowingStream<Data, Error>.makeStream(bufferingPolicy: .unbounded)
        let m = method.uppercased()
        var frame: [String: Any] = ["t": "hreq", "id": id, "method": m, "path": path, "headers": headers]
        if let body, m != "GET", m != "HEAD" { frame["b"] = Base64URL.encode(body) }
        continuation.onTermination = { [weak self] termination in
            if case .cancelled = termination {
                Task { await self?.cancelRequest(id) }
            }
        }
        let encoded = Data(Self.json(frame).utf8)
        let head: RelayResponseHead = try await withCheckedThrowingContinuation { c in
            httpCalls[id] = HTTPCall(head: c, body: continuation)
            Task { [weak self] in
                do { try await self?.sendEncoded(encoded) } catch { await self?.failCall(id, error) }
            }
        }
        return (head, stream)
    }

    private func failCall(_ id: String, _ error: Error) {
        guard let call = httpCalls.removeValue(forKey: id) else { return }
        call.head?.resume(throwing: error)
        call.body.finish(throwing: error)
    }

    private func cancelRequest(_ id: String) async {
        guard httpCalls.removeValue(forKey: id) != nil else { return }
        try? await sendFrame(["t": "hcancel", "id": id])
    }

    // MARK: WebSocket

    func openSocket(path: String) async throws -> TunneledSocket {
        try await connect()
        counter += 1
        let id = "w\(counter)"
        let socket = TunneledSocket(id: id, tunnel: self)
        sockets[id] = socket
        try await withCheckedThrowingContinuation { (c: CheckedContinuation<Void, Error>) in
            pendingOpens[id] = c
            Task { [weak self] in
                do { try await self?.sendFrame(["t": "wopen", "id": id, "path": path]) }
                catch { await self?.failOpen(id, error) }
            }
        }
        return socket
    }

    private func failOpen(_ id: String, _ error: Error) {
        pendingOpens.removeValue(forKey: id)?.resume(throwing: error)
        sockets.removeValue(forKey: id)?._finish()
    }

    func forgetSocket(_ id: String) { sockets[id] = nil }
}
