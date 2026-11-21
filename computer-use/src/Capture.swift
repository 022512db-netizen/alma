import AppKit
import CoreGraphics
import Foundation
import ScreenCaptureKit

/// Screenshots via ScreenCaptureKit.
///
/// We capture *a single window* by its CGWindowID — this means we don't need to
/// raise the window to the front and don't leak other desktop content. The
/// CGWindowID comes from `_AXUIElementGetWindow` on the AX window element.
/// Tracks ScreenCaptureKit calls that are in flight.
///
/// replayd sometimes never answers a capture or an enumeration. The awaiting
/// request then never finishes; the caller gives up and resets its
/// connection; and the next request starts one more capture next to the stuck
/// one. One report: 32 open client fds on the daemon's socket, 3–4 replayd
/// capture threads and 90%+ CPU. So:
///  - while a capture has been stuck for `busyAfter`, new captures fail at
///    once with `capture_busy` instead of piling onto replayd;
///  - a call stuck for `wedgedAfter` means this process's link to replayd is
///    gone. The daemon exits (Daemon.startWedgeWatchdog), the next request
///    spawns a fresh one, and Appshots re-arms on reconnect.
final class SCKWatch {
    static let shared = SCKWatch()
    static let busyAfter: TimeInterval = 8
    static let wedgedAfter: TimeInterval = 45

    private let lock = NSLock()
    private var inFlight: [UInt64: (what: String, since: Date)] = [:]
    private var nextId: UInt64 = 0

    /// The longest-running call, if any.
    func oldest() -> (what: String, age: TimeInterval)? {
        lock.lock(); defer { lock.unlock() }
        guard let o = inFlight.values.min(by: { $0.since < $1.since }) else { return nil }
        return (o.what, Date().timeIntervalSince(o.since))
    }

    private func begin(_ what: String, refuseWhenBusy: Bool) throws -> UInt64 {
        lock.lock(); defer { lock.unlock() }
        if refuseWhenBusy, let o = inFlight.values.min(by: { $0.since < $1.since }),
           Date().timeIntervalSince(o.since) > Self.busyAfter {
            throw CUError(
                code: "capture_busy",
                message: "Screen capture is not responding (\(o.what) has been running for \(Int(Date().timeIntervalSince(o.since)))s).",
                hint: "Try again in a minute; the helper restarts itself if capture stays stuck."
            )
        }
        nextId += 1
        inFlight[nextId] = (what, Date())
        return nextId
    }

    private func end(_ id: UInt64) {
        lock.lock(); defer { lock.unlock() }
        inFlight[id] = nil
    }

    func track<T>(_ what: String, refuseWhenBusy: Bool = true, _ op: () async throws -> T) async throws -> T {
        let id = try begin(what, refuseWhenBusy: refuseWhenBusy)
        defer { end(id) }
        return try await op()
    }
}

/// Memoizes `SCShareableContent.current`.
///
/// Every call enumerates every window and display on the system through
/// replayd/WindowServer and logs to the unified log. The Activity Recorder
/// (every few seconds) and the Computer Use PIP pump (3 fps) used to do that
/// for every single frame, which kept the whole machine busy for a lookup whose
/// answer almost never changes. Displays are reused for `displayTTL`; window
/// lookups reuse the list for `windowTTL` and re-enumerate once on a miss (a
/// window opened after the last enumeration). Failed captures invalidate.
actor ShareableContentCache {
    static let shared = ShareableContentCache()

    private let displayTTL: TimeInterval = 30
    private let windowTTL: TimeInterval = 2
    private var content: SCShareableContent?
    private var fetchedAt: Date = .distantPast
    private var inFlight: Task<SCShareableContent, Error>?

    /// Last time an enumeration succeeded; the permission probe reuses it.
    private(set) var lastSuccess: Date = .distantPast

    func invalidate() {
        content = nil
        fetchedAt = .distantPast
    }

    private func fresh(maxAge: TimeInterval) async throws -> SCShareableContent {
        if let c = content, Date().timeIntervalSince(fetchedAt) < maxAge { return c }
        // Coalesce concurrent callers onto one enumeration.
        if let t = inFlight { return try await t.value }
        // Tracked, never refused: a refusal here would read as "not granted".
        let t = Task { try await SCKWatch.shared.track("enumerate", refuseWhenBusy: false) { try await SCShareableContent.current } }
        inFlight = t
        defer { inFlight = nil }
        do {
            let c = try await t.value
            content = c
            fetchedAt = Date()
            lastSuccess = fetchedAt
            return c
        } catch {
            invalidate()
            // The most common failure here is a missing Screen Recording
            // permission; surface it as our structured error.
            throw CUError.scDenied()
        }
    }

    func display(id: CGDirectDisplayID?) async throws -> SCDisplay {
        func pick(_ c: SCShareableContent) -> SCDisplay? {
            if let did = id, let found = c.displays.first(where: { $0.displayID == did }) { return found }
            return id == nil ? c.displays.first : nil
        }
        if let d = pick(try await fresh(maxAge: displayTTL)) { return d }
        // Asked-for display missing from the cached list: it may be new.
        invalidate()
        let c = try await fresh(maxAge: displayTTL)
        if let d = pick(c) ?? c.displays.first { return d }
        throw CUError.internalError("No shareable display available")
    }

    func window(id: CGWindowID) async throws -> SCWindow? {
        if let w = try await fresh(maxAge: windowTTL).windows.first(where: { $0.windowID == id }) { return w }
        invalidate()
        return try await fresh(maxAge: windowTTL).windows.first(where: { $0.windowID == id })
    }

    /// Screen Recording granted? Reuses a recent successful enumeration
    /// instead of enumerating again just to answer a yes/no question.
    func permissionGranted() async -> Bool {
        if Date().timeIntervalSince(lastSuccess) < displayTTL { return true }
        do { _ = try await fresh(maxAge: displayTTL); return true } catch { return false }
    }
}

enum Capture {

    struct Result {
        let path: String
        let width: Int
        let height: Int
        /// Whether the Mac's cursor is drawn in the picture, when the
        /// capture decided it (nil: as it always was).
        var showsCursor: Bool? = nil
    }

    /// Synchronous one-shot capture via `CGWindowListCreateImage`. Returns
    /// in microseconds vs `SCScreenshotManager.captureImage`'s 200-500ms
    /// async wait (SCK has to wait for the next frame buffer). API is
    /// deprecated on macOS 14+ but still fully functional on macOS 14, 15,
    /// 26 — Apple won't remove it anytime soon. We use it for Appshots
    /// specifically because the human perception of "instant" requires
    /// <100ms, which SCK can't hit.
    ///
    /// Returns nil if the window isn't on-screen or screen-recording
    /// permission is missing (the C API silently returns a 1x1 image in
    /// some failure modes, so we check size).
    static func captureWindowFast(windowId: CGWindowID, outputPath: String, maxWidth: Int?) -> Result? {
        let opts: CGWindowImageOption = [.boundsIgnoreFraming, .bestResolution]
        guard let image = CGWindowListCreateImage(.null, .optionIncludingWindow, windowId, opts) else {
            return nil
        }
        if image.width <= 1 || image.height <= 1 {
            return nil
        }
        let scaled: CGImage
        if let cap = maxWidth, cap > 0, image.width > cap {
            let ratio = Double(cap) / Double(image.width)
            let targetW = cap
            let targetH = max(1, Int(Double(image.height) * ratio))
            scaled = resizeCGImage(image, to: CGSize(width: targetW, height: targetH)) ?? image
        } else {
            scaled = image
        }
        do {
            try writeJPEG(scaled, to: outputPath)
        } catch {
            return nil
        }
        return Result(path: outputPath, width: scaled.width, height: scaled.height)
    }

    static func resizeCGImage(_ image: CGImage, to size: CGSize) -> CGImage? {
        let width = Int(size.width)
        let height = Int(size.height)
        let colorSpace = image.colorSpace ?? CGColorSpaceCreateDeviceRGB()
        let bitmapInfo = image.bitmapInfo.rawValue
        guard let context = CGContext(
            data: nil,
            width: width,
            height: height,
            bitsPerComponent: image.bitsPerComponent,
            bytesPerRow: 0,
            space: colorSpace,
            bitmapInfo: bitmapInfo
        ) else { return nil }
        context.interpolationQuality = .high
        context.draw(image, in: CGRect(origin: .zero, size: size))
        return context.makeImage()
    }

    static func captureWindow(windowId: CGWindowID, outputPath: String, maxWidth: Int?) async throws -> Result {
        guard let target = try await ShareableContentCache.shared.window(id: windowId) else {
            throw CUError.internalError("No SCWindow with id \(windowId) (was the window closed?)")
        }

        let filter = SCContentFilter(desktopIndependentWindow: target)
        let config = SCStreamConfiguration()
        // SCWindow.frame is in points; SCStreamConfiguration wants pixels.
        // The display's backing scale gives us the pixel density — assume the
        // target display matches the window's owning screen (good enough for
        // v1; multi-display refinement can come later).
        let scale = NSScreen.main?.backingScaleFactor ?? 2.0
        let srcW = max(1, target.frame.width)
        let srcH = max(1, target.frame.height)
        var targetW = Int(srcW * scale)
        var targetH = Int(srcH * scale)
        if let cap = maxWidth, cap > 0, targetW > cap {
            let ratio = Double(cap) / Double(targetW)
            targetW = cap
            targetH = max(1, Int(Double(targetH) * ratio))
        }
        config.width = targetW
        config.height = targetH
        config.showsCursor = false
        config.capturesAudio = false
        if #available(macOS 14.0, *) {
            config.ignoreShadowsSingleWindow = true
        }
        // We want still frames, not a stream.
        config.minimumFrameInterval = CMTime(value: 1, timescale: 60)

        let image: CGImage
        if #available(macOS 14.0, *) {
            image = try await SCKWatch.shared.track("window capture") { try await SCScreenshotManager.captureImage(contentFilter: filter, configuration: config) }
        } else {
            image = try await captureImageFallback(filter: filter, config: config)
        }

        try writeJPEG(image, to: outputPath)
        return Result(path: outputPath, width: image.width, height: image.height)
    }

    /// Full-display capture via ScreenCaptureKit. Used by the Activity Recorder
    /// so its frequent background captures + JPEG encoding happen in *this*
    /// process instead of blocking the Electron main process (where
    /// `desktopCapturer.getSources()` + `nativeImage.toJPEG()` were causing UI
    /// jank). Captures the whole display; downscales the long edge to `maxWidth`
    /// and encodes at the given JPEG `quality` (0.0–1.0).
    /// `showsCursor` false leaves the Mac's cursor out of the picture: the
    /// phone draws its own pointer (mouse mode), and the Mac's, baked in,
    /// would be a second one trailing it.
    ///
    /// `oneShot` is for a caller that takes a picture every few seconds
    /// for hours, the Activity Recorder: WindowServer copies the display
    /// once, with no ScreenCaptureKit stream. `SCScreenshotManager` sets up
    /// and tears down a whole SCStream per picture; measured on an M-series
    /// Mac, that cost WindowServer ~100 ms of CPU a picture against ~28 ms
    /// for the one-shot copy, and a user saw WindowServer at 60–300% with
    /// the recorder's stream churn in its log. The copy has no cursor in it.
    static func captureDisplay(displayID: CGDirectDisplayID?, outputPath: String, maxWidth: Int?, quality: Double, showsCursor: Bool = true, oneShot: Bool = false) async throws -> Result {
        // Without Screen Recording the one-shot copy is the wallpaper alone,
        // not an error; ScreenCaptureKit below says what is missing.
        if oneShot, CGPreflightScreenCaptureAccess(),
           let r = try? captureLegacy(displayID: displayID, outputPath: outputPath, maxWidth: maxWidth, quality: quality)
        {
            return Result(path: r.path, width: r.width, height: r.height, showsCursor: false)
        }
        // A locked Mac lists no displays to ScreenCaptureKit; the legacy
        // display capture still sees the lock screen, so the phone keeps
        // a picture to unlock from.
        if LockScreen.isLocked {
            return try captureLegacy(displayID: displayID, outputPath: outputPath, maxWidth: maxWidth, quality: quality)
        }
        do {
            return try await captureDisplaySCK(displayID: displayID, outputPath: outputPath, maxWidth: maxWidth, quality: quality, showsCursor: showsCursor)
        } catch {
            // The session can lock between the check and the capture.
            if LockScreen.isLocked {
                return try captureLegacy(displayID: displayID, outputPath: outputPath, maxWidth: maxWidth, quality: quality)
            }
            throw error
        }
    }

    private static func captureLegacy(displayID: CGDirectDisplayID?, outputPath: String, maxWidth: Int?, quality: Double) throws -> Result {
        let image = try LockScreen.captureDisplay(displayID: displayID, maxWidth: maxWidth)
        try writeJPEG(image, to: outputPath, quality: quality)
        return Result(path: outputPath, width: image.width, height: image.height)
    }

    private static func captureDisplaySCK(displayID: CGDirectDisplayID?, outputPath: String, maxWidth: Int?, quality: Double, showsCursor: Bool) async throws -> Result {
        let display = try await ShareableContentCache.shared.display(id: displayID)

        let filter = SCContentFilter(display: display, excludingWindows: [])
        let config = SCStreamConfiguration()
        // SCDisplay.width/height are in points; multiply by backing scale for pixels.
        let scale = NSScreen.screens.first(where: { ($0.deviceDescription[NSDeviceDescriptionKey("NSScreenNumber")] as? CGDirectDisplayID) == display.displayID })?.backingScaleFactor
            ?? NSScreen.main?.backingScaleFactor ?? 2.0
        var targetW = max(1, Int(Double(display.width) * scale))
        var targetH = max(1, Int(Double(display.height) * scale))
        if let cap = maxWidth, cap > 0, targetW > cap {
            let ratio = Double(cap) / Double(targetW)
            targetW = cap
            targetH = max(1, Int(Double(targetH) * ratio))
        }
        config.width = targetW
        config.height = targetH
        config.showsCursor = showsCursor
        config.capturesAudio = false
        config.minimumFrameInterval = CMTime(value: 1, timescale: 60)

        let image: CGImage
        do {
            if #available(macOS 14.0, *) {
                image = try await SCKWatch.shared.track("display capture") { try await SCScreenshotManager.captureImage(contentFilter: filter, configuration: config) }
            } else {
                image = try await captureImageFallback(filter: filter, config: config)
            }
        } catch {
            // A cached SCDisplay can go stale (display unplugged, permission
            // revoked); drop it so the next capture enumerates afresh.
            await ShareableContentCache.shared.invalidate()
            throw error
        }

        try writeJPEG(image, to: outputPath, quality: quality)
        return Result(path: outputPath, width: image.width, height: image.height, showsCursor: showsCursor)
    }

    @available(macOS, deprecated: 14.0, message: "Use SCScreenshotManager.captureImage")
    private static func captureImageFallback(filter: SCContentFilter, config: SCStreamConfiguration) async throws -> CGImage {
        // Pre-14 fallback: spin up a one-shot stream, grab a single frame.
        // (Kept minimal — a v1 nicety for users on Sonoma betas.)
        throw CUError.internalError("SCScreenshotManager requires macOS 14+. Please update macOS.")
    }

    static func writeJPEG(_ image: CGImage, to path: String, quality: Double = 0.85) throws {
        let url = URL(fileURLWithPath: path)
        // Ensure the parent directory exists.
        try? FileManager.default.createDirectory(
            at: url.deletingLastPathComponent(), withIntermediateDirectories: true
        )
        let bitmap = NSBitmapImageRep(cgImage: image)
        let clamped = max(0.1, min(1.0, quality))
        guard let data = bitmap.representation(using: .jpeg, properties: [.compressionFactor: clamped]) else {
            throw CUError.internalError("Failed to encode JPEG.")
        }
        try data.write(to: url, options: .atomic)
    }
}
