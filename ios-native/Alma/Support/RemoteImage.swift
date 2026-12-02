// Images that live on the Mac: fetched through the backend so gallery-cache
// URLs resolve over the tunnel, with a small in-memory cache of decoded
// pictures over the bytes AlmaAPI keeps on disk (DiskCache).

import ImageIO
import SwiftUI
import UIKit

/// Images in chats are kept at the size they are drawn, not as sent: a
/// Mac screenshot decodes to 30 MB, and an agent's session holds dozens.
/// Sixty of them at full size took a 3 GB iPhone past its memory limit
/// with a few sessions open. The full picture is decoded only for the
/// viewer (`fullImage`), which lets go of it when it closes.
@MainActor
final class ImageCache {
    static let shared = ImageCache()
    /// Longest side of a chat image, in pixels, at the least: a full-width
    /// bubble on a 3x phone. A wide picture gets more (`chatPixels`).
    nonisolated static let displayPixels = 1600
    /// The tallest a chat image is drawn, in points (RemoteImage's default).
    nonisolated static let displayHeight: CGFloat = 260
    private let images: NSCache<NSString, UIImage> = {
        let c = NSCache<NSString, UIImage>()
        c.totalCostLimit = 96 << 20
        return c
    }()
    private var inflight: [String: Task<UIImage?, Never>] = [:]
    private var memoryWatch: NSObjectProtocol?

    private init() {
        memoryWatch = NotificationCenter.default.addObserver(
            forName: UIApplication.didReceiveMemoryWarningNotification, object: nil, queue: .main
        ) { [images] _ in images.removeAllObjects() }
    }

    /// Already loaded: what a context menu's preview draws without waiting.
    func cached(_ url: String) -> UIImage? { images.object(forKey: url as NSString) }

    func image(for url: String, api: AlmaAPI?) async -> UIImage? {
        if let i = cached(url) { return i }
        if let t = inflight[url] { return await t.value }
        let screen = Self.screenPixels()
        let task = Task<UIImage?, Never> {
            guard let api, let data = try? await api.imageData(url: url) else { return nil }
            return await Task.detached(priority: .userInitiated) {
                Self.decode(data, maxPixels: Self.displayPixels, screen: screen)
            }.value
        }
        inflight[url] = task
        let img = await task.value
        inflight[url] = nil
        if let img { images.setObject(img, forKey: url as NSString, cost: Self.bytes(img)) }
        return img
    }

    /// The picture as sent, for the full-screen viewer and saving. Not kept
    /// decoded; its bytes come from the disk cache when the chat showed it.
    func fullImage(for url: String, api: AlmaAPI?) async -> UIImage? {
        guard let api, let data = try? await api.imageData(url: url) else { return nil }
        return await Task.detached(priority: .userInitiated) { Self.decode(data, maxPixels: nil) }.value
    }

    /// The screen's longest side and the tallest chat image, in pixels.
    private static func screenPixels() -> (long: Int, tall: Int) {
        let screen = UIApplication.shared.connectedScenes.compactMap { ($0 as? UIWindowScene)?.screen }.first
        let scale = screen?.scale ?? 2
        let bounds = screen?.bounds.size ?? CGSize(width: 1024, height: 1366)
        return (Int(max(bounds.width, bounds.height) * scale), Int(displayHeight * scale))
    }

    /// Longest side to decode a w x h picture at for the chat: as many pixels
    /// as it can be drawn with — up to `tall` high and the screen's width —
    /// and never fewer than `floor`. A 4:1 screenshot drawn 260 pt tall on an
    /// iPad is over 2000 px wide, and came out soft at 1600.
    nonisolated static func chatPixels(w: Int, h: Int, floor: Int, screen: (long: Int, tall: Int)) -> Int {
        guard w > 0, h > 0 else { return floor }
        let drawn = w > h ? min(screen.long, screen.tall * w / h) : screen.tall
        return min(max(floor, drawn), max(w, h))
    }

    /// Decoded now, off the main thread, so drawing it later costs nothing
    /// and its memory is known. `maxPixels` shrinks a larger image to fit;
    /// with `screen`, a wide one keeps what that screen can show of it.
    nonisolated static func decode(_ data: Data, maxPixels: Int?, screen: (long: Int, tall: Int)? = nil) -> UIImage? {
        guard let source = CGImageSourceCreateWithData(data as CFData, [kCGImageSourceShouldCache: false] as CFDictionary)
        else { return nil }
        var options: [CFString: Any] = [
            kCGImageSourceCreateThumbnailFromImageAlways: true,
            kCGImageSourceCreateThumbnailWithTransform: true,
            kCGImageSourceShouldCacheImmediately: true,
        ]
        let props = CGImageSourceCopyPropertiesAtIndex(source, 0, nil) as? [CFString: Any]
        let w = props?[kCGImagePropertyPixelWidth] as? Int ?? 0, h = props?[kCGImagePropertyPixelHeight] as? Int ?? 0
        if let maxPixels {
            options[kCGImageSourceThumbnailMaxPixelSize] = screen.map { chatPixels(w: w, h: h, floor: maxPixels, screen: $0) } ?? maxPixels
        } else if w > 0, h > 0 {
            options[kCGImageSourceThumbnailMaxPixelSize] = max(w, h)
        }
        if let cg = CGImageSourceCreateThumbnailAtIndex(source, 0, options as CFDictionary) {
            return UIImage(cgImage: cg)
        }
        // Formats ImageIO can't thumbnail (rare): the plain decode.
        return UIImage(data: data)
    }

    private static func bytes(_ image: UIImage) -> Int {
        guard let cg = image.cgImage else { return 1 << 20 }
        return cg.bytesPerRow * cg.height
    }
}

struct RemoteImage: View {
    let url: String
    var maxHeight: CGFloat = 260
    /// Optional: a context menu's preview is drawn in its own host, which
    /// doesn't carry the app's environment. Reading it as required crashed
    /// the app on a long press of a message with an image in it; there the
    /// image comes from the cache, already loaded on screen.
    @Environment(AppModel.self) private var app: AppModel?
    @Environment(Lightbox.self) private var lightbox: Lightbox?
    @State private var image: UIImage?
    @State private var failed = false

    var body: some View {
        Group {
            if let image {
                Button {
                    lightbox?.show(image, url: url)
                } label: {
                    if DevFlags.imageNoFit {
                        Image(uiImage: image).resizable().aspectRatio(contentMode: .fit).frame(maxHeight: maxHeight)
                            .clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
                    } else {
                        FitImageLayout(aspect: image.size.height > 0 ? image.size.width / image.size.height : 1, maxHeight: maxHeight) {
                            Image(uiImage: image)
                                .resizable()
                                .clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
                        }
                    }
                }
                .buttonStyle(.pressable)
                .accessibilityLabel("Image")
                .accessibilityHint("Opens full screen")
            } else {
                RoundedRectangle(cornerRadius: 14, style: .continuous)
                    .fill(Theme.Surface.code)
                    .frame(width: 160, height: 120)
                    .overlay {
                        if failed { Image(systemName: "photo").foregroundStyle(.tertiary) } else { ProgressView() }
                    }
            }
        }
        .task(id: url) {
            image = await ImageCache.shared.image(for: url, api: app?.api)
            failed = image == nil
        }
    }
}

/// A picture's size from its shape alone: as tall as `maxHeight` lets it,
/// and narrower when the width offered is less. `aspectRatio(.fit)` in a
/// horizontal scroll view (no width offered) took the picture's own pixel
/// size instead — a screenshot under an agent's Read row stood 1125 pt tall
/// in a 200 pt frame, and the chat showed a screenful of nothing after it.
struct FitImageLayout: Layout {
    let aspect: CGFloat
    let maxHeight: CGFloat

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let a = aspect.isFinite && aspect > 0 ? aspect : 1
        var w = maxHeight * a
        if let pw = proposal.width, pw.isFinite, pw > 0, w > pw { w = pw }
        return CGSize(width: w, height: w / a)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        for v in subviews { v.place(at: bounds.origin, proposal: ProposedViewSize(bounds.size)) }
    }
}
