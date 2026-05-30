import AppKit
import CoreGraphics
import Foundation
import ScreenCaptureKit

/// Screenshots via ScreenCaptureKit.
///
/// We capture *a single window* by its CGWindowID — this means we don't need to
/// raise the window to the front and don't leak other desktop content. The
/// CGWindowID comes from `_AXUIElementGetWindow` on the AX window element.
enum Capture {

    struct Result {
        let path: String
        let width: Int
        let height: Int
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

    private static func resizeCGImage(_ image: CGImage, to size: CGSize) -> CGImage? {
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
        let content: SCShareableContent
        do {
            content = try await SCShareableContent.current
        } catch {
            // The most common failure here is a missing Screen Recording
            // permission; surface it as our structured error.
            throw CUError.scDenied()
        }
        guard let target = content.windows.first(where: { $0.windowID == windowId }) else {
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
            image = try await SCScreenshotManager.captureImage(contentFilter: filter, configuration: config)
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
    static func captureDisplay(displayID: CGDirectDisplayID?, outputPath: String, maxWidth: Int?, quality: Double) async throws -> Result {
        let content: SCShareableContent
        do {
            content = try await SCShareableContent.current
        } catch {
            throw CUError.scDenied()
        }
        let display: SCDisplay
        if let did = displayID, let found = content.displays.first(where: { $0.displayID == did }) {
            display = found
        } else if let first = content.displays.first {
            display = first
        } else {
            throw CUError.internalError("No shareable display available")
        }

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
        config.showsCursor = true
        config.capturesAudio = false
        config.minimumFrameInterval = CMTime(value: 1, timescale: 60)

        let image: CGImage
        if #available(macOS 14.0, *) {
            image = try await SCScreenshotManager.captureImage(contentFilter: filter, configuration: config)
        } else {
            image = try await captureImageFallback(filter: filter, config: config)
        }

        try writeJPEG(image, to: outputPath, quality: quality)
        return Result(path: outputPath, width: image.width, height: image.height)
    }

    @available(macOS, deprecated: 14.0, message: "Use SCScreenshotManager.captureImage")
    private static func captureImageFallback(filter: SCContentFilter, config: SCStreamConfiguration) async throws -> CGImage {
        // Pre-14 fallback: spin up a one-shot stream, grab a single frame.
        // (Kept minimal — a v1 nicety for users on Sonoma betas.)
        throw CUError.internalError("SCScreenshotManager requires macOS 14+. Please update macOS.")
    }

    private static func writeJPEG(_ image: CGImage, to path: String, quality: Double = 0.85) throws {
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
