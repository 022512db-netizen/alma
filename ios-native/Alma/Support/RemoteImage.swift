// Images that live on the Mac: fetched through the backend so gallery-cache
// URLs resolve over the tunnel, with a small in-memory cache.

import SwiftUI
import UIKit

@MainActor
final class ImageCache {
    static let shared = ImageCache()
    private var images: [String: UIImage] = [:]
    private var inflight: [String: Task<UIImage?, Never>] = [:]

    func image(for url: String, api: AlmaAPI?) async -> UIImage? {
        if let i = images[url] { return i }
        if let t = inflight[url] { return await t.value }
        let task = Task<UIImage?, Never> {
            guard let api, let data = try? await api.imageData(url: url), let img = UIImage(data: data) else { return nil }
            return img
        }
        inflight[url] = task
        let img = await task.value
        inflight[url] = nil
        if let img {
            if images.count > 60 { images.removeAll() }
            images[url] = img
        }
        return img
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
                    Image(uiImage: image)
                        .resizable()
                        .aspectRatio(contentMode: .fit)
                        .frame(maxHeight: maxHeight)
                        .clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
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
