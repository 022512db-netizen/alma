// The Mac's whole desktop on the phone, live, with the phone's touches
// going back as real mouse and keyboard input. Talks to `/ws/screen` on
// the Mac: a `status` with the display's size, JPEG `frame`s until a WebRTC
// upgrade carries the picture as video (ScreenRTC is the same BrowserRTC
// peer the Browser tab uses), and `pointer`/`scroll`/`text`/`key` going
// up. Positions on the wire are fractions (0…1) of the display, so a
// phone never needs to know the Mac's point size or scale.
//
// The model is shared by the Screen tab and the floating thumbnail over
// the chat, which may both be up at once: it stays connected while
// anyone holds it (`retain`/`release`) and goes away after the last.

import Foundation
import Observation
import SwiftUI
import WebRTC

/// One of the computer's monitors, as the Mac/PC offers it for the picker.
struct ScreenDisplayChoice: Identifiable, Equatable {
    let id: Int
    let name: String
    let width: Int
    let height: Int
    /// The one the computer shows when the phone hasn't picked (the main
    /// display; on Hyprland/Sway the focused monitor).
    let primary: Bool

    init?(_ json: JSONValue) {
        guard let id = json["id"]?.double else { return nil }
        self.id = Int(id)
        width = Int(json["width"]?.double ?? 0)
        height = Int(json["height"]?.double ?? 0)
        primary = json["primary"]?.bool ?? false
        let name = json["name"]?.string?.trimmingCharacters(in: .whitespaces) ?? ""
        self.name = name.isEmpty ? "Display" : name
    }
}

@MainActor @Observable
final class ScreenLiveModel: Identifiable {
    private unowned let app: AppModel

    /// The last JPEG frame of the display (dropped once video draws).
    private(set) var frame: UIImage?
    /// The display's size in Mac points: the coordinate space of input.
    private(set) var displaySize: CGSize = .zero
    private(set) var displayId: Int?
    /// The computer's monitors when it has several to choose from (empty
    /// when it has one, or is an Alma that doesn't offer a choice).
    private(set) var displays: [ScreenDisplayChoice] = []
    /// The monitor the phone asked for; nil follows the computer's own pick.
    @ObservationIgnored private var chosenDisplayId: Int?
    /// "jpeg", "video" (Chromium screen capture) or "video-jpeg" (video
    /// painted from the helper's screenshots).
    private(set) var mode = "jpeg"
    /// The Mac has a display and the helper app to drive it.
    private(set) var bound = false
    /// The socket is open.
    private(set) var connected = false
    private(set) var lastError: String?
    /// The Mac sits behind its lock screen: the picture is the lock screen
    /// and the password can unlock it from here.
    private(set) var locked = false
    private(set) var unlockState: ScreenUnlockState = .idle
    @ObservationIgnored private var rememberPending: String?
    @ObservationIgnored private var autoAttempt = false
    /// The remembered password was tried for this lock already: a wrong one
    /// is not typed again and again.
    @ObservationIgnored private var autoUnlockTried = false
    /// Voice input, shared by the Screen tab and the full-screen page.
    let dictation = Dictation()
    /// True for a moment after the Mac's clipboard landed on the phone.
    private(set) var clipboardNotice = false
    @ObservationIgnored private var clipboardNoticeTask: Task<Void, Never>?

    private(set) var videoTrack: RTCVideoTrack?
    private(set) var rtcState = "idle"
    /// The Mac encoder's own numbers, every couple of seconds while video streams.
    private(set) var link: ScreenLinkStats?
    var videoReady = false
    var rtcActive: Bool { rtcState == "connected" && videoTrack != nil && videoReady }
    /// Something to draw: a JPEG or the live track.
    var hasPicture: Bool { frame != nil || rtcActive }

    @ObservationIgnored private var rtc: BrowserRTC?
    @ObservationIgnored private var rtcAttempts = 0
    @ObservationIgnored private var rtcRetry: Task<Void, Never>?
    @ObservationIgnored private var videoWatchdog: Task<Void, Never>?
    @ObservationIgnored private var socket: (any BackendSocket)?
    @ObservationIgnored private var socketLoop: Task<Void, Never>?
    @ObservationIgnored private var holders = 0
    @ObservationIgnored private var decoding = false
    @ObservationIgnored private var pendingFrame: Data?
    @ObservationIgnored private var scrollRemainder = CGVector(dx: 0, dy: 0)
    @ObservationIgnored private var lastFrameAt: Date?

    init(app: AppModel) { self.app = app }

    /// The status line's word on the picture: the display's size, and once
    /// video streams the rate it arrives at; `detail` spells out codec,
    /// frame rate, quantizer and whether the link went through a relay.
    func pictureStatus(detail: Bool) -> String {
        let size = displaySize
        let dims = size.width > 0 ? "\(Int(size.width)) × \(Int(size.height))" : "Display"
        guard rtcActive else { return dims }
        guard let link else { return "\(dims) · Live" }
        return detail ? link.detail : "\(dims) · \(link.brief)"
    }

    // MARK: - Lifetime

    /// A view that shows the screen came up; the first one opens the socket.
    func retain() {
        holders += 1
        if holders == 1 { connect() }
    }

    /// …and went away; the last one closes it.
    func release() {
        holders = max(0, holders - 1)
        if holders == 0 { disconnect() }
    }

    func reconnect() {
        disconnect()
        if holders > 0 { connect() }
    }

    /// Show another of the computer's monitors: the socket reopens on it.
    func choose(display id: Int) {
        guard id != displayId else { return }
        chosenDisplayId = id
        displayId = id
        displaySize = .zero
        reconnect()
    }

    private func connect() {
        guard socketLoop == nil, let backend = app.api?.backend else { return }
        lastError = nil
        socketLoop = Task { [weak self] in
            var attempt = 0
            while !Task.isCancelled {
                guard let self else { return }
                do {
                    let s = try await backend.socket(path: chosenDisplayId.map { "/ws/screen?display=\($0)" } ?? "/ws/screen")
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
                guard !Task.isCancelled else { return }
                connected = false
                bound = false
                stopRTC(state: "closed")
                rtcAttempts = 0
                attempt += 1
                let delay = min(8.0, 1.0 * pow(1.6, Double(attempt - 1)))
                try? await Task.sleep(for: .seconds(delay))
            }
        }
    }

    private func disconnect() {
        socketLoop?.cancel()
        socketLoop = nil
        stopRTC(state: "closed")
        rtcAttempts = 0
        if let s = socket { Task { await s.close() } }
        socket = nil
        connected = false
        bound = false
        frame = nil
        locked = false
        unlockState = .idle
        autoUnlockTried = false
        dictation.cancel()
    }

    #if DEBUG
    /// A drawn stand-in desktop for headless runs with no Mac picture.
    private func seedFakeFrame() {
        let size = CGSize(width: 1920, height: 1080)
        let image = UIGraphicsImageRenderer(size: CGSize(width: 960, height: 540)).image { ctx in
            UIColor(red: 0.16, green: 0.18, blue: 0.24, alpha: 1).setFill()
            ctx.fill(CGRect(x: 0, y: 0, width: 960, height: 540))
            UIColor(white: 1, alpha: 0.9).setFill()
            ctx.fill(CGRect(x: 0, y: 0, width: 960, height: 24))
            UIColor(white: 1, alpha: 0.12).setFill()
            ctx.fill(CGRect(x: 120, y: 80, width: 560, height: 380))
            ctx.fill(CGRect(x: 700, y: 140, width: 220, height: 300))
        }
        frame = image
        if displaySize == .zero { displaySize = size }
    }
    #else
    private func seedFakeFrame() {}
    #endif

    #if DEBUG
    /// Feed a message as if the Mac had sent it (screenshot runs).
    func debugReceive(_ json: JSONValue) { handle(json) }
    #endif

    private func handle(_ json: JSONValue) {
        switch json["type"]?.string {
        case "status":
            bound = json["bound"]?.bool ?? false
            if let w = json["width"]?.double, let h = json["height"]?.double, w > 0, h > 0 {
                displaySize = CGSize(width: w, height: h)
            }
            if let id = json["displayId"]?.double { displayId = Int(id) }
            if let list = json["displays"]?.array {
                displays = list.compactMap(ScreenDisplayChoice.init)
            }
            if let m = json["mode"]?.string { mode = m }
            setLocked((json["locked"]?.bool ?? false) || DevFlags.screenLocked)
            // A clean status clears a complaint from before, such as the
            // ask to approve sharing, so it isn't shown as a failure later.
            lastError = json["error"]?.string ?? (bound ? nil : lastError)
            if !bound { frame = nil }
            if bound { requestRTC() }
            if bound, frame == nil, DevFlags.screenFakeFrame { seedFakeFrame() }
        case "frame":
            guard let b64 = json["data"]?.string, let data = Data(base64Encoded: b64) else { return }
            if !bound { bound = true; requestRTC() }
            enqueue(data)
        case "viewport":
            if let w = json["width"]?.double, let h = json["height"]?.double, w > 0, h > 0 {
                displaySize = CGSize(width: w, height: h)
            }
        case "rtc_offer":
            guard let sdp = json["sdp"]?.string, let rtc else { return }
            rtc.accept(offer: sdp, iceServers: json["iceServers"], relayOnly: DevFlags.rtcRelayOnly)
        case "rtc_ice":
            if let c = json["candidate"] { rtc?.add(ice: c) }
        case "rtc":
            let state = json["state"]?.string ?? ""
            if state == "failed" || state == "closed" || state == "unavailable" { stopRTC(state: state) }
        case "rtc_stats":
            guard rtc != nil else { return }
            link = ScreenLinkStats(json)
        case "unlock_result":
            finishUnlock(json)
        case "error":
            lastError = json["message"]?.string
        case "clipboard":
            // Copied on the Mac while we watch: it is the phone's now too.
            guard let text = json["text"]?.string, !text.isEmpty else { return }
            UIPasteboard.general.string = text
            clipboardNotice = true
            clipboardNoticeTask?.cancel()
            clipboardNoticeTask = Task { @MainActor [weak self] in
                try? await Task.sleep(for: .milliseconds(2400))
                guard !Task.isCancelled else { return }
                self?.clipboardNotice = false
            }
        default:
            break
        }
    }

    // MARK: - Lock screen

    /// The Keychain entry for this computer's login password, if the user
    /// chose to remember it. It stays on this phone and travels to the Mac
    /// only over the paired, end-to-end encrypted link.
    private var passwordKey: String? {
        app.pairing.map { "screen-unlock.\($0.id)" }
    }

    var hasRememberedPassword: Bool {
        passwordKey.flatMap(Keychain.get) != nil
    }

    func forgetPassword() {
        if let key = passwordKey { Keychain.remove(key) }
    }

    func unlock(password: String, remember: Bool) {
        guard locked, !password.isEmpty, unlockState != .unlocking else { return }
        rememberPending = remember ? password : nil
        autoAttempt = false
        if !remember { forgetPassword() }
        unlockState = .unlocking
        sendOnSocket(["type": "unlock", "password": .string(password)])
    }

    /// Lock the computer from the phone.
    func lockComputer() {
        guard bound else { return }
        autoUnlockTried = true
        sendOnSocket(["type": "lock"])
    }

    private func setLocked(_ now: Bool) {
        guard now != locked else { return }
        locked = now
        // The Mac renegotiates video around the lock screen: allow it.
        rtcAttempts = 0
        if now {
            unlockState = .idle
            tryRememberedPassword()
        } else {
            unlockState = .idle
            autoUnlockTried = false
        }
    }

    /// Unlock with the remembered password once per lock, as remote-desktop
    /// apps do, so the phone lands on the desktop rather than the lock screen.
    private func tryRememberedPassword() {
        guard locked, !autoUnlockTried, let key = passwordKey, let password = Keychain.get(key) else { return }
        autoUnlockTried = true
        rememberPending = nil
        autoAttempt = true
        unlockState = .unlocking
        sendOnSocket(["type": "unlock", "password": .string(password)])
    }

    private func finishUnlock(_ json: JSONValue) {
        let outcome = json["outcome"]?.string ?? "error"
        let pending = rememberPending
        rememberPending = nil
        switch outcome {
        case "unlocked", "not_locked":
            if let pending, let key = passwordKey { try? Keychain.set(pending, for: key) }
            unlockState = .idle
            Haptics.notify(.success)
        case "still_locked":
            // A remembered password that no longer works (changed on the
            // Mac) is dropped rather than tried again on every visit.
            if autoAttempt { forgetPassword() }
            unlockState = .failed("That password didn't unlock the computer.")
            Haptics.notify(.error)
        default:
            unlockState = .failed(json["error"]?.string ?? "Couldn't unlock the computer.")
            Haptics.notify(.error)
        }
    }

    // MARK: - WebRTC upgrade

    private func requestRTC() {
        guard !DevFlags.rtcDisabled, rtc == nil, rtcRetry == nil, connected, socket != nil else { return }
        guard rtcAttempts < 3 else { return }
        rtcAttempts += 1
        videoReady = false
        rtcState = "connecting"
        let peer = BrowserRTC { [weak self] event in
            guard let self else { return }
            switch event {
            case .answer(let sdp):
                sendOnSocket(["type": "rtc_answer", "sdp": .string(sdp)])
            case .ice(let c):
                sendOnSocket(["type": "rtc_ice", "candidate": c])
            case .state(let state):
                NSLog("[ScreenLive] rtc %@", state)
                rtcState = state
                if state == "connected" { watchForVideo() }
                if state == "failed" || state == "closed" {
                    stopRTC(state: state)
                    scheduleRTCRetry()
                }
            case .track(let track):
                videoTrack = track
            case .inputChannelOpen:
                break
            }
        }
        rtc = peer
        sendOnSocket(["type": "rtc_start", "relayOnly": .bool(DevFlags.rtcRelayOnly)])
    }

    /// The Mac stops sending stills once the link connects, so a video the
    /// phone cannot draw (a decoder that refuses the stream, packets that
    /// never arrive) would leave the picture empty for good. With no first
    /// frame soon after connecting, fall back to stills for this session.
    private func watchForVideo() {
        videoWatchdog?.cancel()
        videoWatchdog = Task { [weak self] in
            try? await Task.sleep(for: .seconds(5))
            guard let self, !Task.isCancelled, rtcState == "connected", !videoReady else { return }
            NSLog("[ScreenLive] no video frame 5s after connecting; staying on stills")
            rtcAttempts = 3
            stopRTC(state: "failed")
        }
    }

    private func scheduleRTCRetry() {
        guard rtcRetry == nil, rtcAttempts < 3 else { return }
        rtcRetry = Task { [weak self] in
            try? await Task.sleep(for: .seconds(6 * Double(self?.rtcAttempts ?? 1)))
            guard let self, !Task.isCancelled else { return }
            rtcRetry = nil
            if bound { requestRTC() }
        }
    }

    private func stopRTC(state: String) {
        rtcRetry?.cancel()
        rtcRetry = nil
        videoWatchdog?.cancel()
        videoWatchdog = nil
        let had = rtc != nil
        rtc?.close()
        rtc = nil
        videoTrack = nil
        videoReady = false
        link = nil
        rtcState = had ? state : "idle"
        if had { sendOnSocket(["type": "rtc_stop"]) }
    }

    // MARK: - Frames

    private func enqueue(_ data: Data) {
        pendingFrame = data
        guard !decoding else { return }
        decoding = true
        Task { await drainFrames() }
    }

    private func drainFrames() async {
        while let data = pendingFrame {
            pendingFrame = nil
            let image = await Task.detached(priority: .userInitiated) { () -> UIImage? in
                guard let img = UIImage(data: data) else { return nil }
                return img.preparingForDisplay() ?? img
            }.value
            if let image {
                frame = image
                lastFrameAt = Date()
                if displaySize == .zero { displaySize = image.size }
            }
        }
        decoding = false
    }

    // MARK: - Input (display points → fractions)

    private func send(_ msg: JSONValue) {
        if let rtc, rtcState == "connected", rtc.send(msg) { return }
        sendOnSocket(msg)
    }

    private func sendOnSocket(_ msg: JSONValue) {
        guard let socket else { return }
        Task { try? await socket.send(text: msg.text) }
    }

    private func fraction(_ p: CGPoint) -> (JSONValue, JSONValue)? {
        guard displaySize.width > 0, displaySize.height > 0 else { return nil }
        let fx = min(max(p.x / displaySize.width, 0), 1)
        let fy = min(max(p.y / displaySize.height, 0), 1)
        return (.number((fx * 10_000).rounded() / 10_000), .number((fy * 10_000).rounded() / 10_000))
    }

    /// A tap lands as a left click (two quick ones make a double click on
    /// the Mac, which counts them itself).
    func click(at p: CGPoint) {
        guard let (x, y) = fraction(p) else { return }
        send(["type": "pointer", "action": "click", "x": x, "y": y])
    }

    func rightClick(at p: CGPoint) {
        guard let (x, y) = fraction(p) else { return }
        send(["type": "pointer", "action": "right", "x": x, "y": y])
    }

    /// A finger dragging the picture by `d` (display points) moves the
    /// content the same way: the Mac scrolls naturally.
    func scroll(at p: CGPoint, by d: CGVector) {
        guard let (x, y) = fraction(p) else { return }
        // `d` arrives as the page's scroll delta (finger drag reversed);
        // the Mac wants the finger's own movement.
        scrollRemainder.dx -= d.dx
        scrollRemainder.dy -= d.dy
        let dx = scrollRemainder.dx.rounded(.towardZero)
        let dy = scrollRemainder.dy.rounded(.towardZero)
        guard dx != 0 || dy != 0 else { return }
        scrollRemainder.dx -= dx
        scrollRemainder.dy -= dy
        send(["type": "scroll", "x": x, "y": y, "dx": .number(dx), "dy": .number(dy)])
    }

    /// ⌘ ⌃ ⌥ ⇧ held from the keyboard bar, applied to the next key or
    /// character (or every one, while locked).
    var modifiers = ScreenModifiers()

    /// Text the phone's keyboard composed. With a modifier held from the
    /// bar, each character is a key press instead, so ⌃ then "c" is ⌃C.
    func type(_ text: String) {
        guard !text.isEmpty else { return }
        if modifiers.isActive {
            for ch in text {
                if let combo = RemoteKeyMap.combo(forCharacter: ch, adding: modifiers.held) {
                    send(["type": "key", "key": .string(combo)])
                } else {
                    send(["type": "text", "text": .string(String(ch))])
                }
            }
            modifiers.consume()
            return
        }
        send(["type": "text", "text": .string(text)])
    }

    /// A key or combo in the helper's spelling: "Enter", "Escape", "cmd+c", "up".
    /// Modifiers held from the bar join it.
    func key(_ name: String) {
        let combo = modifiers.isActive ? RemoteKeyMap.join(name, adding: modifiers.held) : name
        modifiers.consume()
        send(["type": "key", "key": .string(combo)])
    }

    /// A combo exactly as given, bar modifiers aside: auto-repeat of a held
    /// hardware key.
    func rawKey(_ combo: String) {
        send(["type": "key", "key": .string(combo)])
    }

    /// Put the phone's clipboard on the Mac's and paste it there. Reading
    /// the pasteboard is what shows the system's paste notice, so this
    /// only happens on an explicit tap.
    @discardableResult
    func pastePhoneClipboard() -> Bool {
        guard let text = UIPasteboard.general.string, !text.isEmpty else { return false }
        send(["type": "clipboard", "text": .string(text), "paste": .bool(true)])
        return true
    }
}

/// What the Mac's encoder reported for the video link (see `rtc_stats` in
/// screen-live.ts). The numbers explain a soft picture: a low rate with
/// `limit == "bandwidth"` is the network, a high quantizer is the encoder
/// starved of bits, `relay` in the path means TURN carried it.
struct ScreenLinkStats: Equatable {
    var width = 0
    var height = 0
    var fps = 0
    var kbps = 0
    var targetKbps = 0
    var qp = 0
    var rttMs = 0
    var codec = ""
    var profile = ""
    var encoder = ""
    var path = ""
    var limit = ""

    init(_ json: JSONValue) {
        width = json["width"]?.int ?? 0
        height = json["height"]?.int ?? 0
        fps = json["fps"]?.int ?? 0
        kbps = json["kbps"]?.int ?? 0
        targetKbps = json["targetKbps"]?.int ?? 0
        qp = json["qp"]?.int ?? 0
        rttMs = json["rttMs"]?.int ?? 0
        codec = json["codec"]?.string ?? ""
        profile = json["profile"]?.string ?? ""
        encoder = json["encoder"]?.string ?? ""
        path = json["path"]?.string ?? ""
        limit = json["limit"]?.string ?? ""
    }

    /// "4.2 Mbit/s" (what is actually arriving right now).
    var brief: String {
        kbps >= 1000 ? String(format: "%.1f Mbit/s", Double(kbps) / 1000) : "\(kbps) kbit/s"
    }

    private var codecName: String {
        let name = codec.isEmpty ? "video" : codec
        guard name.lowercased() == "h264", profile.count == 6 else { return name }
        switch profile.prefix(2) {
        case "64": return "H.264 High"
        case "4d": return "H.264 Main"
        default: return "H.264 Baseline"
        }
    }

    private var pathName: String {
        if path.contains("relay") { return "relay" }
        if path.contains("srflx") || path.contains("prflx") { return "direct" }
        return path.isEmpty || path.contains("?") ? "" : "local"
    }

    /// "H.264 High · 1920×1080 · 24 fps · 4.2 Mbit/s · QP 24 · direct"
    var detail: String {
        var parts = [codecName]
        if width > 0 { parts.append("\(width)×\(height)") }
        parts.append("\(fps) fps")
        parts.append(brief)
        if qp > 0 { parts.append("QP \(qp)") }
        if !pathName.isEmpty { parts.append(pathName) }
        if rttMs > 0 { parts.append("\(rttMs) ms") }
        if limit == "bandwidth" || limit == "cpu" { parts.append("\(limit)-limited") }
        return parts.joined(separator: " · ")
    }
}

enum ScreenUnlockState: Equatable {
    case idle
    case unlocking
    case failed(String)
}
