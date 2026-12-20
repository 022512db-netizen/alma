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
    enum LoadOutcome: Sendable {
        case loaded(UIImage)
        /// Transient error (link drop, timeout, 5xx, decode of partial bytes): safe to retry.
        case retryable
        /// Not found (404): worth one short retry in case a transcript image write is landing.
        case notFound
        /// Permanent client rejection (400/403/415) or invalid URL.
        case permanent
    }

    private var inflight: [String: Task<LoadOutcome, Never>] = [:]
    /// Last scope that populated each URL, so context-menu previews (which run
    /// in a host without `AppModel` in the environment) still find it cached.
    private var lastScopeForURL: [String: String] = [:]
    private var memoryWatch: NSObjectProtocol?

    private init() {
        memoryWatch = NotificationCenter.default.addObserver(
            forName: UIApplication.didReceiveMemoryWarningNotification, object: nil, queue: .main
        ) { [weak self] _ in
            MainActor.assumeIsolated {
                self?.images.removeAllObjects()
                self?.lastScopeForURL.removeAll()
            }
        }
    }

    static func cacheKey(for url: String, scope: String?) -> String {
        guard let scope, !scope.isEmpty else { return url }
        return "\(scope)\n\(url)"
    }

    /// Already loaded: what a context menu's preview draws without waiting.
    func cached(_ url: String, scope: String? = nil) -> UIImage? {
        if let hit = images.object(forKey: Self.cacheKey(for: url, scope: scope) as NSString) { return hit }
        if scope == nil, let last = lastScopeForURL[url] {
            return images.object(forKey: Self.cacheKey(for: url, scope: last) as NSString)
        }
        return nil
    }

    func image(for url: String, api: AlmaAPI?) async -> UIImage? {
        if case .loaded(let img) = await load(url: url, api: api) { return img }
        return nil
    }

    func load(url: String, api: AlmaAPI?) async -> LoadOutcome {
        let key = Self.cacheKey(for: url, scope: api?.scope)
        if let i = images.object(forKey: key as NSString) { return .loaded(i) }
        if let t = inflight[key] { return await t.value }
        guard let api else { return .retryable }
        let screen = Self.screenPixels()
        let task = Task<LoadOutcome, Never> {
            let data: Data
            do {
                data = try await api.imageData(url: url)
            } catch let e as APIError {
                Log.app.info("image load HTTP \(e.status) for \(url): \(e.message)")
                if e.status == 404 { return .notFound }
                if (400..<500).contains(e.status) && e.status != 408 && e.status != 429 { return .permanent }
                return .retryable
            } catch {
                Log.app.info("image load failed for \(url): \(error.localizedDescription)")
                return .retryable
            }
            guard let decoded = await Task.detached(priority: .userInitiated, operation: {
                Self.decode(data, maxPixels: Self.displayPixels, screen: screen)
            }).value else {
                Log.app.info("image decode failed for \(url) (\(data.count) bytes)")
                api.forgetImage(url: url)
                return .retryable
            }
            return .loaded(decoded)
        }
        inflight[key] = task
        let outcome = await task.value
        if inflight[key] == task { inflight[key] = nil }
        if case .loaded(let img) = outcome {
            images.setObject(img, forKey: key as NSString, cost: Self.bytes(img))
            if let scope = api.scope, !scope.isEmpty { lastScopeForURL[url] = scope }
        }
        return outcome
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
    @Environment(\.herdrComputer) private var computer
    @State private var image: UIImage?
    @State private var failed = false
    @State private var retryTick = 0

    /// Transient retry delays before showing the tappable retry placeholder.
    nonisolated static let retryDelays: [Duration] = [.milliseconds(600), .seconds(1.5), .seconds(3)]

    private var resolvedAPI: AlmaAPI? { app?.api(on: computer) }
    private var resolvedScope: String? { resolvedAPI?.scope ?? computer ?? app?.pairing?.id }
    /// Changes whenever the connection owning this image becomes ready again.
    private var linkSignal: String {
        let hasAPI = resolvedAPI != nil ? "1" : "0"
        if let computer {
            let up = app?.agents(on: computer)?.connected == true ? "1" : "0"
            return "\(computer):\(hasAPI):\(up)"
        }
        let online = app?.status == .online ? "1" : "0"
        let route = app?.route?.rawValue ?? "-"
        let gen = app?.connectionGeneration ?? 0
        return "\(gen):\(hasAPI):\(online):\(route)"
    }

    var body: some View {
        let shown = image ?? ImageCache.shared.cached(url, scope: resolvedScope)
        Group {
            if let shown {
                Button {
                    lightbox?.show(shown, url: url)
                } label: {
                    if DevFlags.imageNoFit {
                        Image(uiImage: shown).resizable().aspectRatio(contentMode: .fit).frame(maxHeight: maxHeight)
                            .clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
                    } else {
                        FitImageLayout(aspect: shown.size.height > 0 ? shown.size.width / shown.size.height : 1, maxHeight: maxHeight) {
                            Image(uiImage: shown)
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
                        if failed {
                            Image(systemName: "photo").foregroundStyle(.tertiary)
                        } else {
                            ProgressView()
                        }
                    }
                    .contentShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
                    .onTapGesture {
                        guard failed else { return }
                        failed = false
                        retryTick &+= 1
                    }
                    .accessibilityLabel(failed ? "Image failed to load" : "Loading image")
                    .accessibilityHint(failed ? "Tap to retry" : "")
                    .accessibilityAddTraits(failed ? .isButton : [])
            }
        }
        .onChange(of: linkSignal) { _, _ in
            // Auto-retry a failed image as soon as its link comes back up.
            if failed, image == nil, resolvedAPI != nil {
                failed = false
                retryTick &+= 1
            }
        }
        .task(id: "\(resolvedScope ?? "")\n\(resolvedAPI != nil)\n\(url)\n\(retryTick)") {
            if let cached = ImageCache.shared.cached(url, scope: resolvedScope) {
                image = cached
                failed = false
                return
            }
            guard let api = resolvedAPI else {
                // Keep the spinner while waiting for the Mac's API to attach
                // (context-menu previews without AppModel fall back quietly).
                if app == nil { failed = true }
                return
            }
            failed = false
            var attempt = 0
            while !Task.isCancelled {
                switch await ImageCache.shared.load(url: url, api: api) {
                case .loaded(let loaded):
                    guard !Task.isCancelled else { return }
                    image = loaded
                    failed = false
                    return
                case .permanent:
                    guard !Task.isCancelled else { return }
                    failed = true
                    return
                case .notFound:
                    guard attempt == 0 else {
                        guard !Task.isCancelled else { return }
                        failed = true
                        return
                    }
                    attempt += 1
                    try? await Task.sleep(for: .milliseconds(500))
                case .retryable:
                    guard attempt < Self.retryDelays.count else {
                        guard !Task.isCancelled else { return }
                        failed = true
                        return
                    }
                    let delay = Self.retryDelays[attempt]
                    attempt += 1
                    try? await Task.sleep(for: delay)
                }
            }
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
