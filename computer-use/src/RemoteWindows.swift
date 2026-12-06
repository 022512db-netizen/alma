import AppKit
import ApplicationServices
import CoreGraphics
import Foundation
import ImageIO
import UniformTypeIdentifiers

/// Single windows for the phone's remote control (`/ws/screen?window=`).
///
/// The phone can control one app's window instead of the whole desktop: the
/// picture is that window alone, and a tap's 0…1 fractions are fractions of
/// the window, mapped here onto wherever the window sits right now (it may
/// move or resize while the phone watches). CGWindowList needs no
/// Accessibility and is cheap enough to ask on every input event.
enum RemoteWindows {

    struct Info {
        let id: CGWindowID
        let pid: pid_t
        let app: String
        let bundleId: String?
        let title: String
        let bounds: CGRect
    }

    /// Owners whose layer-0 windows are system chrome, not something to control.
    private static let ignoredOwners: Set<String> = [
        "Window Server", "Dock", "Control Center", "Notification Center", "SystemUIServer",
        "WindowManager", "Spotlight", "loginwindow", "screencaptureui", "TextInputMenuAgent",
    ]

    /// The windows a person would call "a window": on screen, ordinary
    /// layer, a real size. Front to back.
    static func list() -> [Info] {
        let opts: CGWindowListOption = [.excludeDesktopElements, .optionOnScreenOnly]
        guard let arr = CGWindowListCopyWindowInfo(opts, kCGNullWindowID) as? [[String: Any]] else { return [] }
        let me = ProcessInfo.processInfo.processIdentifier
        var out: [Info] = []
        for w in arr {
            guard let info = info(w), info.pid != me else { continue }
            let layer = (w[kCGWindowLayer as String] as? Int) ?? 0
            let alpha = (w[kCGWindowAlpha as String] as? Double) ?? 1
            guard layer == 0, alpha > 0.05 else { continue }
            guard info.bounds.width >= 120, info.bounds.height >= 80 else { continue }
            guard !ignoredOwners.contains(info.app) else { continue }
            out.append(info)
        }
        return out
    }

    /// Where the window is now, or nil once it is closed, minimised or hidden.
    static func find(_ id: CGWindowID) -> Info? {
        guard
            let arr = CGWindowListCopyWindowInfo(.optionIncludingWindow, id) as? [[String: Any]],
            let w = arr.first,
            (w[kCGWindowIsOnscreen as String] as? Bool) == true
        else { return nil }
        return info(w)
    }

    private static func info(_ w: [String: Any]) -> Info? {
        guard
            let id = w[kCGWindowNumber as String] as? CGWindowID,
            let pid = w[kCGWindowOwnerPID as String] as? pid_t,
            let b = w[kCGWindowBounds as String] as? [String: Any]
        else { return nil }
        let rect = CGRect(
            x: (b["X"] as? CGFloat) ?? 0, y: (b["Y"] as? CGFloat) ?? 0,
            width: (b["Width"] as? CGFloat) ?? 0, height: (b["Height"] as? CGFloat) ?? 0
        )
        let running = NSRunningApplication(processIdentifier: pid)
        let app = running?.localizedName ?? (w[kCGWindowOwnerName as String] as? String) ?? "App"
        return Info(
            id: id, pid: pid, app: app, bundleId: running?.bundleIdentifier,
            title: (w[kCGWindowName as String] as? String) ?? "", bounds: rect
        )
    }

    /// The display that holds most of the window (its centre).
    static func displayID(for rect: CGRect) -> CGDirectDisplayID {
        var id: CGDirectDisplayID = 0
        var count: UInt32 = 0
        if CGGetDisplaysWithPoint(CGPoint(x: rect.midX, y: rect.midY), 1, &id, &count) == .success, count > 0 {
            return id
        }
        return CGMainDisplayID()
    }

    // MARK: - Picker art

    /// The app's icon as a 64 px PNG, base64.
    static func iconPNG(pid: pid_t, side: Int = 64) -> String? {
        guard let icon = NSRunningApplication(processIdentifier: pid)?.icon else { return nil }
        guard let rep = NSBitmapImageRep(
            bitmapDataPlanes: nil, pixelsWide: side, pixelsHigh: side, bitsPerSample: 8,
            samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB,
            bytesPerRow: 0, bitsPerPixel: 0
        ) else { return nil }
        NSGraphicsContext.saveGraphicsState()
        NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: rep)
        icon.draw(in: NSRect(x: 0, y: 0, width: side, height: side))
        NSGraphicsContext.restoreGraphicsState()
        return rep.representation(using: .png, properties: [:])?.base64EncodedString()
    }

    private typealias WindowListCreateImageFn = @convention(c) (CGRect, UInt32, UInt32, UInt32) -> Unmanaged<CGImage>?
    private static let cachedWindowListCreateImage: WindowListCreateImageFn? = {
        guard let sym = dlsym(UnsafeMutableRawPointer(bitPattern: -2), "CGWindowListCreateImage") else { return nil }
        return unsafeBitCast(sym, to: WindowListCreateImageFn.self)
    }()

    /// A small snapshot of the window for the picker, base64 JPEG (thread-safe via ImageIO).
    static func thumbnail(_ id: CGWindowID, maxWidth: Int) -> (data: String, width: Int, height: Int)? {
        guard let image = windowImage(id, best: false) else { return nil }
        let scaled = scale(image, maxWidth: maxWidth)
        let buf = NSMutableData()
        guard let dest = CGImageDestinationCreateWithData(buf as CFMutableData, UTType.jpeg.identifier as CFString, 1, nil) else {
            return nil
        }
        CGImageDestinationAddImage(dest, scaled, [kCGImageDestinationLossyCompressionQuality: 0.6] as CFDictionary)
        guard CGImageDestinationFinalize(dest) else { return nil }
        return ((buf as Data).base64EncodedString(), scaled.width, scaled.height)
    }

    // MARK: - Capture

    /// The window alone (occluding windows left out), as a JPEG file.
    static func capture(_ id: CGWindowID, outputPath: String, maxWidth: Int?, quality: Double) throws -> Capture.Result {
        guard let image = windowImage(id, best: true) else {
            // Still listed but no pixels: Screen Recording, not a closed window.
            if find(id) != nil { throw CUError.internalError("The window could not be captured (is Screen Recording allowed?)") }
            throw CUError.internalError("window_closed: the window is no longer on screen")
        }
        let scaled = maxWidth.map { scale(image, maxWidth: $0) } ?? image
        try Capture.writeJPEG(scaled, to: outputPath, quality: quality)
        return Capture.Result(path: outputPath, width: scaled.width, height: scaled.height)
    }

    private static func windowImage(_ id: CGWindowID, best: Bool) -> CGImage? {
        // Looked up once at run time like LockScreen's display capture: the SDK
        // marks it obsoleted, the system still ships it, and it returns in
        // microseconds where ScreenCaptureKit waits for the next frame.
        guard let fn = cachedWindowListCreateImage else { return nil }
        let opts: CGWindowImageOption = best ? [.boundsIgnoreFraming, .bestResolution] : [.boundsIgnoreFraming, .nominalResolution]
        guard
            let image = fn(.null, CGWindowListOption.optionIncludingWindow.rawValue, id, opts.rawValue)?
                .takeRetainedValue(),
            image.width > 1, image.height > 1
        else { return nil }
        return image
    }

    private static func scale(_ image: CGImage, maxWidth: Int) -> CGImage {
        guard maxWidth > 0, image.width > maxWidth else { return image }
        let h = max(1, Int(Double(image.height) * Double(maxWidth) / Double(image.width)))
        return Capture.resizeCGImage(image, to: CGSize(width: maxWidth, height: h)) ?? image
    }

    // MARK: - Focus

    /// Bring the window to the front so a click lands on it, not on
    /// whatever covers it.
    static func bringForward(_ info: Info) {
        // CPS first: since macOS 14 an app in the background (the helper)
        // asking another to activate may simply be refused.
        if !restoreFrontProcess(pid: info.pid) {
            NSRunningApplication(processIdentifier: info.pid)?.activate(options: [])
        }
        if AXIsProcessTrusted() {
            try? AXBridge.raise(bundle: nil, pid: info.pid, windowId: info.id)
        }
    }

    /// The window's close button pressed (Accessibility: there is no other
    /// way to close another app's window the way its own button does).
    static func close(_ info: Info) throws {
        guard AXIsProcessTrusted() else { throw CUError.axDenied() }
        try AXBridge.close(pid: info.pid, windowId: info.id)
    }

    /// The window at the phone's shape: `want` points (the phone's picture,
    /// as its display would be made), cut to the room its screen leaves
    /// under the menu bar and beside the Dock, the aspect kept, its middle
    /// where the window's was as far as the room allows. Shown alone on
    /// the phone it fills the picture as an app of the phone's own would.
    static func fit(_ info: Info, to want: CGSize) throws -> CGRect {
        guard AXIsProcessTrusted() else { throw CUError.axDenied() }
        let room = visibleRoom(for: info.bounds)
        let f = fitted(want, around: info.bounds, in: room)
        return try AXBridge.setFrame(pid: info.pid, windowId: info.id, to: f)
    }

    /// Where `fit` puts a window now at `now` for `want` points in `room`.
    static func fitted(_ want: CGSize, around now: CGRect, in room: CGRect) -> CGRect {
        guard want.width > 0, want.height > 0, room.width > 0, room.height > 0 else { return now }
        let s = min(1, room.width / want.width, room.height / want.height)
        let w = (want.width * s).rounded(.down), h = (want.height * s).rounded(.down)
        let x = min(max(now.midX - w / 2, room.minX), room.maxX - w)
        let y = min(max(now.midY - h / 2, room.minY), room.maxY - h)
        return CGRect(x: x.rounded(), y: y.rounded(), width: w, height: h)
    }

    /// Back to `frame`, unless the window has since been moved or resized
    /// on the Mac (`expect` is where the phone left it): that was someone
    /// at the computer, and theirs stays.
    static func place(_ info: Info, at frame: CGRect, expect: CGRect?) throws -> CGRect? {
        guard AXIsProcessTrusted() else { throw CUError.axDenied() }
        if let expect, !near(info.bounds, expect) { return nil }
        return try AXBridge.setFrame(pid: info.pid, windowId: info.id, to: frame)
    }

    private static func near(_ a: CGRect, _ b: CGRect) -> Bool {
        abs(a.minX - b.minX) <= 3 && abs(a.minY - b.minY) <= 3 && abs(a.width - b.width) <= 3 && abs(a.height - b.height) <= 3
    }

    /// The screen's visible frame (no menu bar, no Dock) in top-left global points.
    static func visibleRoom(for rect: CGRect) -> CGRect {
        let id = displayID(for: rect)
        let screens = NSScreen.screens
        let primaryHeight = screens.first?.frame.height ?? CGDisplayBounds(CGMainDisplayID()).height
        guard let screen = screens.first(where: {
            ($0.deviceDescription[NSDeviceDescriptionKey("NSScreenNumber")] as? NSNumber)?.uint32Value == id
        }) else {
            let b = CGDisplayBounds(id)
            return CGRect(x: b.minX, y: b.minY + 25, width: b.width, height: b.height - 25)
        }
        let v = screen.visibleFrame
        return CGRect(x: v.minX, y: primaryHeight - v.maxY, width: v.width, height: v.height)
    }

    /// Before typing: keys go to the frontmost app, so make it the window's.
    static func ensureFrontmostApp(_ info: Info) {
        guard NSWorkspace.shared.frontmostApplication?.processIdentifier != info.pid else { return }
        bringForward(info)
        usleep(120_000)
    }

    /// Before a press: raise the window when something else covers `point`.
    static func ensureFront(_ info: Info, at point: CGPoint) {
        guard !WindowList.isWindowVisibleAtPoint(windowId: info.id, point: point) else { return }
        bringForward(info)
        usleep(120_000)
    }
}
