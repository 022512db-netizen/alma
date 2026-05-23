import AppKit
import CoreGraphics
import Foundation
import ScreenCaptureKit

/// High-level "take an Appshot" pipeline.
///
/// Codex's equivalent is `SkyComputerUseService` — it owns the frontmost-window
/// query, the ScreenCaptureKit shot, and the AX-text extraction in one
/// process. We do the same thing inside the existing `AlmaComputerUse` daemon
/// so we don't have to ship a second helper bundle.
///
/// Returned shape matches Codex's `target` / capture-update protocol so the
/// renderer-side code reads exactly like theirs.
enum Appshot {

    // MARK: - Frontmost window

    struct FrontmostWindow {
        let bundleIdentifier: String?
        let name: String
        let pid: pid_t
        let windowId: CGWindowID?
        let windowTitle: String?
        let windowFrame: CGRect?
        let iconDataURL: String?
        let scaleFactor: Double

        func toDict() -> [String: Any?] {
            return [
                "bundleIdentifier": bundleIdentifier as Any?,
                "name": name,
                "pid": Int(pid),
                "windowId": windowId.map { Int($0) } as Any?,
                "windowTitle": windowTitle as Any?,
                "windowFrame": windowFrame.map { rectToDict($0) } as Any?,
                "iconDataURL": iconDataURL as Any?,
                "scaleFactor": scaleFactor,
            ]
        }
    }

    /// Return the user's frontmost app + its topmost window. Excludes Alma
    /// itself (we don't want to appshot our own composer).
    static func frontmostWindow(excludeBundleId: String? = nil) -> FrontmostWindow? {
        guard let app = NSWorkspace.shared.frontmostApplication else { return nil }
        if let excl = excludeBundleId, app.bundleIdentifier == excl { return nil }

        let pid = app.processIdentifier
        // Try AX first (rich title + real focused window).
        var windowId: CGWindowID? = nil
        var windowTitle: String? = nil
        var windowFrame: CGRect? = nil
        if let axApp = try? AXBridge.resolveApp(bundle: app.bundleIdentifier, pid: pid),
           let wins = try? AXBridge.windows(of: axApp), !wins.isEmpty
        {
            let focused = wins.first(where: { $0.focused }) ?? wins[0]
            windowId = focused.id
            windowTitle = focused.title
            windowFrame = focused.bounds
        }
        // Fall back to CGWindowList (handles Qt / AX-disabled apps).
        if windowId == nil, let top = WindowList.topWindow(for: pid) {
            windowId = top.id
            windowTitle = top.title
            windowFrame = top.bounds
        }

        let icon = encodeAppIcon(app: app)
        let scale = NSScreen.main?.backingScaleFactor ?? 2.0

        return FrontmostWindow(
            bundleIdentifier: app.bundleIdentifier,
            name: app.localizedName ?? "Unknown",
            pid: pid,
            windowId: windowId,
            windowTitle: windowTitle,
            windowFrame: windowFrame,
            iconDataURL: icon,
            scaleFactor: Double(scale)
        )
    }

    // MARK: - Capture

    struct CaptureResult {
        let imagePath: String
        let width: Int
        let height: Int
        let scaleFactor: Double
        let axText: String
        let app: FrontmostWindow

        func toDict() -> [String: Any?] {
            return [
                "imagePath": imagePath,
                "width": width,
                "height": height,
                "scaleFactor": scaleFactor,
                "axText": axText,
                "app": app.toDict(),
            ]
        }
    }

    /// One-shot Appshot capture: ScreenCaptureKit window image + AX text
    /// outline. Returns a result the renderer can attach as a chat input.
    static func capture(
        bundle: String?,
        pid: pid_t?,
        windowId: CGWindowID?,
        outDir: String,
        store: ElementStore,
        maxWidth: Int? = nil
    ) async throws -> CaptureResult {
        guard AXBridge.isTrusted(prompt: false) else { throw CUError.axDenied() }

        let app = try AXBridge.resolveApp(bundle: bundle, pid: pid)
        // Resolve a real CGWindowID for ScreenCaptureKit.
        let targetWindowId: CGWindowID
        if let wid = windowId {
            targetWindowId = wid
        } else if let firstWin = (try? AXBridge.windows(of: app))?.first(where: { $0.focused }) ?? (try? AXBridge.windows(of: app))?.first {
            targetWindowId = firstWin.id
        } else if let top = WindowList.topWindow(for: app.processIdentifier) {
            targetWindowId = top.id
        } else {
            throw CUError.internalError("Target app has no on-screen window to appshot")
        }

        // Output directory must exist.
        try? FileManager.default.createDirectory(
            at: URL(fileURLWithPath: outDir),
            withIntermediateDirectories: true
        )
        let stamp = Int(Date().timeIntervalSince1970 * 1000)
        let imagePath = (outDir as NSString).appendingPathComponent("appshot-\(stamp)-\(targetWindowId).jpg")

        // Fast path: CGWindowListCreateImage is synchronous (microseconds)
        // and gets us "instant" perception, vs SCK's 200-500ms async wait
        // for a frame. Fall back to SCK only if the sync API returns nil
        // (very rare — typically only on permission errors that SCK would
        // also surface).
        let shot: Capture.Result
        if let fast = Capture.captureWindowFast(
            windowId: targetWindowId,
            outputPath: imagePath,
            maxWidth: maxWidth
        ) {
            shot = fast
        } else {
            shot = try await Capture.captureWindow(
                windowId: targetWindowId,
                outputPath: imagePath,
                maxWidth: maxWidth
            )
        }

        // AX tree → flat text outline. Best-effort: empty string is fine if
        // the app exposes nothing.
        let axText: String
        do {
            let snap = try AXBridge.snapshot(
                bundle: nil,
                pid: app.processIdentifier,
                windowId: targetWindowId,
                depth: 12,
                interactiveOnly: false,
                store: store,
                wakeupSeconds: 0.5
            )
            axText = renderAxOutline(elements: snap.elements, title: snap.windowTitle)
        } catch {
            axText = ""
        }

        let icon = encodeAppIcon(
            app: NSRunningApplication(processIdentifier: app.processIdentifier) ?? app
        )

        var winFrame: CGRect? = nil
        var winTitle: String? = nil
        if let wins = try? AXBridge.windows(of: app),
           let w = wins.first(where: { $0.id == targetWindowId })
        {
            winFrame = w.bounds
            winTitle = w.title
        } else if let entry = WindowList.windows(for: app.processIdentifier).first(where: { $0.id == targetWindowId }) {
            winFrame = entry.bounds
            winTitle = entry.title
        }

        let frontmost = FrontmostWindow(
            bundleIdentifier: app.bundleIdentifier,
            name: app.localizedName ?? "Unknown",
            pid: app.processIdentifier,
            windowId: targetWindowId,
            windowTitle: winTitle,
            windowFrame: winFrame,
            iconDataURL: icon,
            scaleFactor: Double(NSScreen.main?.backingScaleFactor ?? 2.0)
        )

        return CaptureResult(
            imagePath: shot.path,
            width: shot.width,
            height: shot.height,
            scaleFactor: Double(NSScreen.main?.backingScaleFactor ?? 2.0),
            axText: axText,
            app: frontmost
        )
    }

    // MARK: - Helpers

    private static func renderAxOutline(elements: [AXBridge.SerializedElement], title: String?) -> String {
        // Flatten the SerializedElement list into a Markdown-ish outline of
        // "role · title · value" lines. Codex's `axTree` field is a similar
        // text representation that gets fed into the LLM context.
        var lines: [String] = []
        if let title = title, !title.isEmpty {
            lines.append("# \(title)")
            lines.append("")
        }
        for el in elements {
            var parts: [String] = []
            if !el.role.isEmpty { parts.append(el.role) }
            if let t = el.title, !t.isEmpty { parts.append(t) }
            if let v = el.value, !v.isEmpty, v != el.title { parts.append(v) }
            else if let d = el.description, !d.isEmpty { parts.append(d) }
            if parts.isEmpty { continue }
            lines.append("- " + parts.joined(separator: " · "))
        }
        return lines.joined(separator: "\n")
    }

    private static func encodeAppIcon(app: NSRunningApplication) -> String? {
        guard let icon = app.icon else { return nil }
        // Resize to 64×64 — Codex caps at the same size.
        let targetSize = NSSize(width: 64, height: 64)
        let resized = NSImage(size: targetSize)
        resized.lockFocus()
        icon.draw(in: NSRect(origin: .zero, size: targetSize),
                  from: NSRect(origin: .zero, size: icon.size),
                  operation: .sourceOver,
                  fraction: 1.0)
        resized.unlockFocus()
        guard let tiff = resized.tiffRepresentation,
              let rep = NSBitmapImageRep(data: tiff),
              let png = rep.representation(using: .png, properties: [:])
        else { return nil }
        return "data:image/png;base64," + png.base64EncodedString()
    }

    private static func rectToDict(_ r: CGRect) -> [String: Any] {
        return [
            "x": r.origin.x,
            "y": r.origin.y,
            "width": r.size.width,
            "height": r.size.height,
        ]
    }
}
