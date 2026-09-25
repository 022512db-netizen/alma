// The phone's window onto the Mac's in-app browser. `/ws/iab/<threadId>`
// streams the sidebar browser's screencast as JPEG frames and takes taps,
// scrolls and typing back; this model keeps the latest decoded frame and
// the page's address, and speaks the socket's small JSON protocol.
//
// Frames are decoded off the main thread one at a time. A frame that lands
// while another is decoding replaces the one waiting, never queues behind
// it, so a slow link shows a late picture rather than a growing backlog.

import Foundation
import Observation
import UIKit

@MainActor @Observable
final class BrowserLiveModel {
    private unowned let app: AppModel

    /// The most recent frame, ready to draw.
    private(set) var frame: UIImage?
    /// CSS-pixel size of the page viewport the frame covers.
    private(set) var frameSize: CGSize = .zero
    private(set) var url: String = ""
    private(set) var title: String = ""
    private(set) var loading = false
    /// The Mac has a browser tab bound for this thread's workspace.
    private(set) var bound = false
    /// The socket is open (frames can arrive).
    private(set) var connected = false
    private(set) var lastError: String?

    @ObservationIgnored private var socket: (any BackendSocket)?
    @ObservationIgnored private var socketLoop: Task<Void, Never>?
    @ObservationIgnored private var connectedFor: String?
    @ObservationIgnored private var decoding = false
    @ObservationIgnored private var pendingFrame: (Data, CGSize)?
    @ObservationIgnored private var scrollRemainder = CGVector(dx: 0, dy: 0)

    init(app: AppModel) { self.app = app }

    var host: String {
        guard let u = URL(string: url), let h = u.host else { return url }
        return h.hasPrefix("www.") ? String(h.dropFirst(4)) : h
    }

    // MARK: - Socket

    func connect(threadId: String) {
        guard connectedFor != threadId, let backend = app.api?.backend else { return }
        disconnect()
        connectedFor = threadId
        lastError = nil
        socketLoop = Task { [weak self] in
            // The Mac restarting (or the relay hiccupping) drops the socket;
            // while the tab is open, keep coming back so the page reappears
            // on its own instead of leaving a stale frame behind.
            var attempt = 0
            while !Task.isCancelled {
                guard let self else { return }
                do {
                    let s = try await backend.socket(path: "/ws/iab/\(threadId)")
                    socket = s
                    connected = true
                    lastError = nil
                    attempt = 0
                    for await m in s.messages {
                        guard case .text(let text) = m, let json = JSONValue.parse(text) else { continue }
                        handle(json)
                    }
                } catch {
                    lastError = error.localizedDescription
                }
                guard connectedFor == threadId, !Task.isCancelled else { return }
                connected = false
                bound = false
                attempt += 1
                let delay = min(8.0, 1.0 * pow(1.6, Double(attempt - 1)))
                try? await Task.sleep(for: .seconds(delay))
            }
        }
    }

    func disconnect() {
        socketLoop?.cancel()
        socketLoop = nil
        if let s = socket { Task { await s.close() } }
        socket = nil
        connectedFor = nil
        connected = false
    }

    private func handle(_ json: JSONValue) {
        switch json["type"]?.string {
        case "status":
            bound = json["bound"]?.bool ?? false
            if let u = json["url"]?.string { url = u }
            if let t = json["title"]?.string { title = t }
            loading = json["loading"]?.bool ?? false
            if let e = json["error"]?.string { lastError = e }
            if !bound { frame = nil; frameSize = .zero }
        case "page":
            if let u = json["url"]?.string { url = u }
            if let t = json["title"]?.string { title = t }
            loading = json["loading"]?.bool ?? false
        case "frame":
            guard let b64 = json["data"]?.string, let data = Data(base64Encoded: b64) else { return }
            let size = CGSize(width: json["width"]?.double ?? 0, height: json["height"]?.double ?? 0)
            bound = true
            enqueue(data, size: size)
        case "error":
            lastError = json["message"]?.string
        default:
            break
        }
    }

    private func enqueue(_ data: Data, size: CGSize) {
        pendingFrame = (data, size)
        guard !decoding else { return }
        decoding = true
        Task { await drainFrames() }
    }

    private func drainFrames() async {
        while let (data, size) = pendingFrame {
            pendingFrame = nil
            let image = await Task.detached(priority: .userInitiated) { () -> UIImage? in
                guard let img = UIImage(data: data) else { return nil }
                return img.preparingForDisplay() ?? img
            }.value
            if let image {
                frame = image
                frameSize = size.width > 0 && size.height > 0 ? size : image.size
            }
        }
        decoding = false
    }

    // MARK: - Input (page coordinates in CSS pixels)

    private func send(_ msg: JSONValue) {
        guard let socket else { return }
        Task { try? await socket.send(text: msg.text) }
    }

    func tap(at p: CGPoint) {
        send(["type": "tap", "x": .number(p.x.rounded()), "y": .number(p.y.rounded())])
    }

    func doubleTap(at p: CGPoint) {
        send(["type": "double_tap", "x": .number(p.x.rounded()), "y": .number(p.y.rounded())])
    }

    /// A finger dragging the page by (dx, dy) CSS px scrolls it the other way.
    func scroll(at p: CGPoint, by d: CGVector) {
        scrollRemainder.dx += d.dx
        scrollRemainder.dy += d.dy
        let dx = scrollRemainder.dx.rounded(.towardZero)
        let dy = scrollRemainder.dy.rounded(.towardZero)
        guard dx != 0 || dy != 0 else { return }
        scrollRemainder.dx -= dx
        scrollRemainder.dy -= dy
        send(["type": "scroll", "x": .number(p.x.rounded()), "y": .number(p.y.rounded()), "dx": .number(dx), "dy": .number(dy)])
    }

    func type(_ text: String) {
        guard !text.isEmpty else { return }
        send(["type": "text", "text": .string(text)])
    }

    func key(_ name: String) {
        send(["type": "key", "key": .string(name)])
    }

    func navigate(_ address: String) {
        let a = address.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !a.isEmpty else { return }
        lastError = nil
        loading = true
        send(["type": "navigate", "url": .string(a)])
    }

    func back() { send(["type": "back"]) }
    func forward() { send(["type": "forward"]) }
    func reload() { send(["type": "reload"]) }
}
