// Doubao's streaming recognizer (Volcengine's big-model ASR, the one behind
// the Doubao input method), with the reader's own Volcengine keys. Audio
// goes up as 16 kHz PCM over a WebSocket in Volcengine's binary framing;
// the whole transcript so far comes back as it is revised, and once the
// last packet is sent the server answers with the settled words.

import AVFoundation
import Foundation

/// The reader's Volcengine credentials, in the Keychain.
struct DoubaoKeys: Sendable {
    var appID: String
    var accessToken: String
    var resourceID: String

    static let defaultResource = "volc.bigasr.sauc.duration"

    private static let appIDKey = "doubao.appID"
    private static let tokenKey = "doubao.accessToken"
    private static let resourceKey = "doubao.resourceID"

    static func load() -> DoubaoKeys? {
        guard let id = Keychain.get(appIDKey), !id.isEmpty,
              let token = Keychain.get(tokenKey), !token.isEmpty else { return nil }
        let resource = Keychain.get(resourceKey).flatMap { $0.isEmpty ? nil : $0 } ?? defaultResource
        return DoubaoKeys(appID: id, accessToken: token, resourceID: resource)
    }

    static func save(appID: String, accessToken: String, resourceID: String) {
        let id = appID.trimmingCharacters(in: .whitespacesAndNewlines)
        let token = accessToken.trimmingCharacters(in: .whitespacesAndNewlines)
        let resource = resourceID.trimmingCharacters(in: .whitespacesAndNewlines)
        if id.isEmpty { Keychain.remove(appIDKey) } else { try? Keychain.set(id, for: appIDKey) }
        if token.isEmpty { Keychain.remove(tokenKey) } else { try? Keychain.set(token, for: tokenKey) }
        if resource.isEmpty || resource == defaultResource { Keychain.remove(resourceKey) } else { try? Keychain.set(resource, for: resourceKey) }
    }
}

final class DoubaoPipe: DictationPipe, @unchecked Sendable {
    private static let endpoint = URL(string: "wss://openspeech.bytedance.com/api/v3/sauc/bigmodel_async")!
    /// 200 ms of 16 kHz 16-bit mono, the packet size Volcengine suggests.
    private static let packetBytes = 6400

    private let keys: DoubaoKeys
    private let mic = MicTap()
    private let lock = NSLock()
    private var socket: URLSessionWebSocketTask?
    private var receiver: Task<Void, Never>?
    private var pending = Data()
    private var transcript = ""
    private var settled: CheckedContinuation<String?, Never>?
    private var finishing = false
    private var stopped = false

    init(keys: DoubaoKeys) { self.keys = keys }

    func start(onText: @escaping @Sendable (String) -> Void,
               onLevel: @escaping @Sendable (Double) -> Void,
               onError: @escaping @Sendable (String) -> Void) async throws {
        var request = URLRequest(url: Self.endpoint)
        request.setValue(keys.appID, forHTTPHeaderField: "X-Api-App-Key")
        request.setValue(keys.accessToken, forHTTPHeaderField: "X-Api-Access-Key")
        request.setValue(keys.resourceID, forHTTPHeaderField: "X-Api-Resource-Id")
        request.setValue(UUID().uuidString, forHTTPHeaderField: "X-Api-Connect-Id")
        let socket = URLSession.shared.webSocketTask(with: request)
        self.socket = socket
        socket.resume()

        let setup: [String: Any] = [
            "user": ["uid": "alma-ios"],
            "audio": ["format": "pcm", "codec": "raw", "rate": 16000, "bits": 16, "channel": 1],
            "request": [
                "model_name": "bigmodel",
                "enable_itn": true,
                "enable_punc": true,
                "enable_ddc": true,
                "result_type": "full",
            ],
        ]
        do {
            try await socket.send(.data(Self.frame(type: 0b0001, flags: 0, serialization: 1,
                                                   payload: try JSONSerialization.data(withJSONObject: setup))))
            // The first reply says whether the keys were taken.
            let first = try await socket.receive()
            if case .failure(let message) = handle(first, onText: onText) { throw Self.error(message) }
        } catch {
            socket.cancel(with: .goingAway, reason: nil)
            throw Self.connectError(error, socket: socket)
        }
        guard !stopped else { return }

        receiver = Task { [weak self] in
            while let self, !self.stopped {
                do {
                    let message = try await socket.receive()
                    switch self.handle(message, onText: onText) {
                    case .failure(let text):
                        self.resumeSettled(nil)
                        onError(text)
                        return
                    case .last:
                        self.resumeSettled(self.currentTranscript)
                        return
                    case .partial:
                        break
                    }
                } catch {
                    let quiet = self.stopped || self.isFinishing
                    self.resumeSettled(nil)
                    if !quiet { onError(String(localized: "Lost the connection to Doubao.")) }
                    return
                }
            }
        }

        let format = AVAudioFormat(commonFormat: .pcmFormatInt16, sampleRate: 16000, channels: 1, interleaved: true)!
        try mic.start(format: format, onLevel: onLevel, onLost: onError) { [weak self] buffer in
            guard let self, let data = buffer.int16ChannelData?[0] else { return }
            let bytes = Data(bytes: data, count: Int(buffer.frameLength) * 2)
            self.lock.lock()
            guard !self.finishing else {
                self.lock.unlock()
                return
            }
            self.pending.append(bytes)
            var packets: [Data] = []
            while self.pending.count >= Self.packetBytes {
                packets.append(self.pending.prefix(Self.packetBytes))
                self.pending.removeFirst(Self.packetBytes)
            }
            self.lock.unlock()
            for p in packets {
                socket.send(.data(Self.frame(type: 0b0010, flags: 0, serialization: 0, payload: p))) { _ in }
            }
        }
    }

    func finish() async -> String? {
        mic.stop()
        let (tail, alreadyStopped) = lock.withLock { () -> (Data, Bool) in
            finishing = true
            defer { pending = Data() }
            return (pending, stopped)
        }
        guard !alreadyStopped, let socket, receiver != nil else { return currentTranscript }
        // Strong local box guarantees the CheckedContinuation resumes exactly once
        // even on Task cancellation, concurrent stop(), or deallocation before timeout.
        return await withTaskCancellationHandler {
            await withCheckedContinuation { c in
                let early: Bool = lock.withLock {
                    if stopped || Task.isCancelled { return true }
                    settled?.resume(returning: nil)
                    settled = c
                    return false
                }
                if early {
                    c.resume(returning: currentTranscript)
                    return
                }
                // The last packet carries the "last" flag; the server then
                // sends the settled transcript and closes.
                socket.send(.data(Self.frame(type: 0b0010, flags: 0b0010, serialization: 0, payload: tail))) { _ in }
                Task {
                    try? await Task.sleep(for: .seconds(4))
                    self.resumeSettled(self.currentTranscript)
                }
            }
        } onCancel: {
            self.resumeSettled(self.currentTranscript)
        }
    }

    func stop() {
        lock.lock()
        stopped = true
        finishing = true
        lock.unlock()
        mic.stop()
        receiver?.cancel()
        receiver = nil
        socket?.cancel(with: .normalClosure, reason: nil)
        socket = nil
        resumeSettled(nil)
    }

    private var isFinishing: Bool {
        lock.lock()
        defer { lock.unlock() }
        return finishing
    }

    private var currentTranscript: String {
        lock.lock()
        defer { lock.unlock() }
        return transcript
    }

    private func resumeSettled(_ text: String?) {
        lock.lock()
        let c = settled
        settled = nil
        lock.unlock()
        c?.resume(returning: text)
    }

    // MARK: Framing

    private enum Reply {
        case partial
        case last
        case failure(String)
    }

    private func handle(_ message: URLSessionWebSocketTask.Message, onText: @Sendable (String) -> Void) -> Reply {
        guard case .data(let data) = message else { return .partial }
        let b = [UInt8](data)
        guard b.count >= 4 else { return .partial }
        let headerSize = Int(b[0] & 0x0f) * 4
        let type = b[1] >> 4
        let flags = b[1] & 0x0f
        let compression = b[2] & 0x0f
        var i = headerSize
        func u32() -> Int? {
            guard i + 4 <= b.count else { return nil }
            defer { i += 4 }
            return Int(b[i]) << 24 | Int(b[i + 1]) << 16 | Int(b[i + 2]) << 8 | Int(b[i + 3])
        }
        func body(_ size: Int) -> Data? {
            guard size >= 0, i + size <= b.count else { return nil }
            let raw = Data(b[i..<(i + size)])
            return compression == 1 ? Self.gunzip(raw) : raw
        }
        switch type {
        case 0b1111:
            let code = u32() ?? 0
            let message = u32().flatMap(body).flatMap { String(data: $0, encoding: .utf8) } ?? ""
            return .failure(Self.describe(code: code, message: message))
        case 0b1001:
            if flags & 0b0001 != 0 { _ = u32() } // sequence number
            if let payload = u32().flatMap(body),
               let json = try? JSONSerialization.jsonObject(with: payload) as? [String: Any],
               let result = json["result"] as? [String: Any],
               let text = result["text"] as? String {
                lock.lock()
                transcript = text
                lock.unlock()
                onText(text)
            }
            return flags & 0b0010 != 0 ? .last : .partial
        default:
            return .partial
        }
    }

    /// Volcengine's frame: a 4-byte header (protocol 1, header 1 word,
    /// message type and flags, serialization and compression), the payload
    /// size, the payload. Nothing is compressed.
    private static func frame(type: UInt8, flags: UInt8, serialization: UInt8, payload: Data) -> Data {
        var d = Data([0x11, type << 4 | flags, serialization << 4, 0x00])
        let n = UInt32(payload.count).bigEndian
        withUnsafeBytes(of: n) { d.append(contentsOf: $0) }
        d.append(payload)
        return d
    }

    /// A gzip member: skip its header, inflate the raw deflate stream.
    private static func gunzip(_ data: Data) -> Data? {
        let b = [UInt8](data)
        guard b.count > 18, b[0] == 0x1f, b[1] == 0x8b else { return data }
        let flags = b[3]
        var i = 10
        if flags & 0x04 != 0, i + 2 <= b.count { i += 2 + (Int(b[i]) | Int(b[i + 1]) << 8) }
        if flags & 0x08 != 0 { while i < b.count, b[i] != 0 { i += 1 }; i += 1 }
        if flags & 0x10 != 0 { while i < b.count, b[i] != 0 { i += 1 }; i += 1 }
        if flags & 0x02 != 0 { i += 2 }
        guard i < b.count - 8 else { return nil }
        return try? (Data(b[i..<(b.count - 8)]) as NSData).decompressed(using: .zlib) as Data
    }

    private static func describe(code: Int, message: String) -> String {
        switch code {
        case 45000001: String(localized: "Doubao didn't accept the request: \(message)")
        case 45000002: String(localized: "Doubao heard no speech.")
        case 45000081: String(localized: "Doubao timed out waiting for audio.")
        default: message.isEmpty ? String(localized: "Doubao error \(code).") : String(localized: "Doubao: \(message)")
        }
    }

    private static func error(_ message: String) -> NSError {
        NSError(domain: "Dictation", code: 4, userInfo: [NSLocalizedDescriptionKey: message])
    }

    private static func connectError(_ error: Error, socket: URLSessionWebSocketTask) -> Error {
        if (error as NSError).domain == "Dictation" { return error }
        switch (socket.response as? HTTPURLResponse)?.statusCode {
        case 401?, 403?: return Self.error(String(localized: "Doubao didn't accept these keys. Check them in Settings → Voice Input."))
        case let code?: return Self.error(String(localized: "Doubao refused the connection (\(code))."))
        case nil: return Self.error(String(localized: "Couldn't reach Doubao: \(error.localizedDescription)"))
        }
    }
}
