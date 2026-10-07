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
    private var heartbeat: Task<Void, Never>?
    private var epoch = 0
    /// When the last big frame was handed to the socket.
    private var lastBulkSend: ContinuousClock.Instant?
    /// Last time a frame arrived from the relay.
    private var lastProgress = ContinuousClock.now
    /// Nothing on the relay side ever pings the phone (the Cloudflare
    /// worker hibernates), so the phone proves the leg itself: a
    /// protocol-level ping to the edge whenever the tunnel has been quiet.
    /// A dead TCP path after a lock, a Wi-Fi/cellular switch or a long
    /// suspend otherwise stays `.ready` for minutes while every request on
    /// it hangs.
    static let heartbeatInterval: Duration = .seconds(20)
    static let pongTimeout: Duration = .seconds(10)
    /// A big frame still draining out (a photo on a slow uplink) queues the
    /// ping behind it, so a missed pong then means "busy", not "dead". The
    /// tunnel used to be torn down mid-upload, the app resent the photo and
    /// the same thing happened again: "reconnecting" forever (Discord
    /// report). `send` returns once the frame is buffered, not written, so
    /// the grace runs from the send; past it, a silent path is dead after all.
    static let sendGrace: Duration = .seconds(120)
    static let bulkFrameBytes = 64 * 1024
    /// How long a request may wait for the Mac's response head, or a
    /// socket for its open acknowledgement, over a live tunnel. Past this
    /// the caller gets an error it can retry instead of a spinner forever.
    static let headTimeout: Duration = .seconds(45)
    /// The head clock starts when the request is queued, so an upload also
    /// gets the time its body needs to drain at a poor uplink's pace;
    /// otherwise a photo on cellular "timed out" while still going up.
    static func headTimeout(bodyBytes: Int) -> Duration {
        headTimeout + .seconds(bodyBytes / slowUplinkBytesPerSecond)
    }
    static let slowUplinkBytesPerSecond = 16 * 1024
    /// Waits between attempts to open the tunnel (see `connect`).
    static let dialRetryDelays: [Duration] = [.seconds(1), .seconds(2), .seconds(3)]

    static func dialFailureReason(status: Int?, error: Error) -> String {
        switch status {
        case 502?, 503?:
            return "Your Mac isn't connected to the relay right now. Make sure it's awake with Alma running, then try again."
        case let code?:
            return "The relay refused the connection (HTTP \(code))."
        case nil:
            return "Couldn't reach the relay: \(error.localizedDescription)"
        }
    }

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
        Log.relay.info("tunnel state \(String(describing: s)) (epoch \(self.epoch))")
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
        Log.relay.info("tunnel dialing (epoch \(self.epoch))")
        let myEpoch = epoch
        setState(.connecting)

        let token = RelayCrypto.routingToken(code: code)
        var comps = URLComponents(url: origin, resolvingAgainstBaseURL: false)!
        comps.scheme = comps.scheme == "http" ? "ws" : "wss"
        comps.path = "/c/\(token)/__alma_e2e__"
        comps.query = nil
        guard let url = comps.url else { throw RelayError.invalidPairing }

        // The relay answers the upgrade itself; a 502 means the Mac is not on
        // the relay right now. A Mac that was asleep or whose connection
        // just dropped dials back in within seconds, so try again briefly
        // before giving up. Surfaced raw, a refused upgrade reads as iOS's
        // "There was a bad response from the server." and says nothing.
        var attempt = 0
        var dialTask: URLSessionWebSocketTask
        while true {
            let config = URLSessionConfiguration.default
            config.waitsForConnectivity = false
            config.timeoutIntervalForRequest = 20
            let session = URLSession(configuration: config)
            let task = session.webSocketTask(with: url)
            dialTask = task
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
                break
            } catch {
                let status = (task.response as? HTTPURLResponse)?.statusCode
                guard epoch == myEpoch else { throw RelayError.closed("Client disconnected") }
                if attempt < Self.dialRetryDelays.count {
                    Log.relay.info("tunnel dial failed (status \(status.map(String.init) ?? "none")): \(error.localizedDescription); retrying")
                    task.cancel(with: .normalClosure, reason: nil)
                    session.invalidateAndCancel()
                    try? await Task.sleep(for: Self.dialRetryDelays[attempt])
                    attempt += 1
                    guard epoch == myEpoch else { throw RelayError.closed("Client disconnected") }
                    continue
                }
                let reason = Self.dialFailureReason(status: status, error: error)
                fail(reason)
                throw RelayError.closed(reason)
            }
        }
        let task = dialTask

        receiveLoop = Task { [weak self] in
            guard let self else { return }
            while !Task.isCancelled {
                do {
                    let message = try await task.receive()
                    guard await self.epoch == myEpoch else { return }
                    await self.noteProgress()
                    await self.handle(message)
                } catch {
                    guard await self.epoch == myEpoch else { return }
                    Log.relay.error("tunnel receive failed: \(error.localizedDescription)")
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
        Log.relay.error("tunnel failed: \(reason)")
        teardown(reason: reason)
    }

    private func teardown(reason: String) {
        epoch += 1
        receiveLoop?.cancel()
        receiveLoop = nil
        heartbeat?.cancel()
        heartbeat = nil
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
        Log.relay.info("tunnel teardown: \(reason); dropping \(self.httpCalls.count) requests, \(self.pendingOpens.count) pending opens, \(self.sockets.count) sockets")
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
        startHeartbeat()
    }

    private func startHeartbeat() {
        heartbeat?.cancel()
        let myEpoch = epoch
        guard let task else { return }
        heartbeat = Task { [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(for: Self.heartbeatInterval)
                guard !Task.isCancelled, let self else { return }
                guard await self.epoch == myEpoch else { return }
                let pinged = ContinuousClock.now
                let alive = await Self.ping(task, timeout: Self.pongTimeout)
                guard !Task.isCancelled, await self.epoch == myEpoch else { return }
                if !alive, await self.isBusy(since: pinged) {
                    Log.relay.info("heartbeat pong late while a send is in flight; keeping the tunnel")
                    continue
                }
                if !alive {
                    await self.fail("Relay tunnel unresponsive")
                    return
                }
                Log.relay.debug("heartbeat ok (epoch \(myEpoch))")
            }
        }
    }

    /// Foreground / network change: prove the tunnel is still there before
    /// anything is sent over it. A dead one is torn down here, so the
    /// sockets redial and the callers see a fresh tunnel instead of a hang.
    func checkAlive() async {
        guard case .ready = state, let task else { return }
        let myEpoch = epoch
        let pinged = ContinuousClock.now
        let alive = await Self.ping(task, timeout: .seconds(5))
        guard epoch == myEpoch else { return }
        if alive || isBusy(since: pinged) {
            Log.relay.info("tunnel alive after resume")
        } else {
            fail("Relay tunnel unresponsive after resume")
        }
    }

    private func noteProgress() {
        lastProgress = .now
    }

    /// The ping went unanswered, but the path is demonstrably working:
    /// a frame arrived since it was sent, or a big frame may still be
    /// draining ahead of it (within `sendGrace`).
    private func isBusy(since pinged: ContinuousClock.Instant) -> Bool {
        if lastProgress >= pinged { return true }
        guard let lastBulkSend else { return false }
        return ContinuousClock.now - lastBulkSend < Self.sendGrace
    }

    /// True when the edge answers the ping in time. The completion handler
    /// of a ping on a dead path may never fire, so it is polled, not awaited.
    private nonisolated static func ping(_ task: URLSessionWebSocketTask, timeout: Duration) async -> Bool {
        let result = PingResult()
        task.sendPing { error in result.set(error == nil) }
        let deadline = ContinuousClock.now + timeout
        while ContinuousClock.now < deadline {
            if let v = result.value { return v }
            try? await Task.sleep(for: .milliseconds(100))
            if Task.isCancelled { return true }
        }
        return result.value ?? false
    }

    private final class PingResult: @unchecked Sendable {
        private let lock = NSLock()
        private var stored: Bool?
        var value: Bool? { lock.lock(); defer { lock.unlock() }; return stored }
        func set(_ v: Bool) { lock.lock(); stored = v; lock.unlock() }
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
            Log.relay.error("socket \(id) werr: \(msg)")
            pendingOpens.removeValue(forKey: id)?.resume(throwing: RelayError.upstream(msg))
            sockets.removeValue(forKey: id)?._finish()
        case "wmsg":
            guard let s = sockets[id] else { return }
            if let text = frame["s"] as? String { s._deliver(.text(text)) }
            else if let b = frame["b"] as? String, let bytes = Base64URL.decode(b) { s._deliver(.data(bytes)) }
        case "wclose":
            Log.relay.info("socket \(id) closed by desktop")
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
        if sealed.count >= Self.bulkFrameBytes { lastBulkSend = .now }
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
            Task { [weak self] in
                try? await Task.sleep(for: Self.headTimeout(bodyBytes: encoded.count))
                await self?.timeOutHead(id)
            }
        }
        return (head, stream)
    }

    private func timeOutHead(_ id: String) {
        guard let call = httpCalls[id], call.head != nil else { return }
        Log.relay.error("request \(id) timed out waiting for the Mac")
        failCall(id, RelayError.upstream("The Mac did not respond in time"))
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
        Log.relay.info("socket \(id) opening \(path)")
        try await withCheckedThrowingContinuation { (c: CheckedContinuation<Void, Error>) in
            pendingOpens[id] = c
            Task { [weak self] in
                do { try await self?.sendFrame(["t": "wopen", "id": id, "path": path]) }
                catch { await self?.failOpen(id, error) }
            }
            Task { [weak self] in
                try? await Task.sleep(for: Self.headTimeout)
                guard let self, await self.pendingOpens[id] != nil else { return }
                Log.relay.error("socket \(id) open timed out")
                await self.failOpen(id, RelayError.upstream("The Mac did not open the socket in time"))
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
