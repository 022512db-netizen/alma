// Full-screen image viewer. Pinch and double-tap to zoom, drag to pan
// when zoomed, pull down to dismiss when not, swipe sideways to the
// conversation's other images. Share and Save to Photos
// live in the chrome, which fades out while the reader is zooming.

import Photos
import SwiftUI
import UIKit

/// Whoever wants to open an image drops it here; ChatView presents it.
@MainActor @Observable
final class Lightbox {
    struct Item: Identifiable {
        let id = UUID()
        let image: UIImage
        let url: String
        /// Open straight into Annotate & Edit (screenshot runs).
        var startAnnotating = false
        /// The images a swipe pages through, `url` among them.
        var urls: [String] = []
    }
    var item: Item?
    /// An annotated image on its way to the message being written.
    var draft: Draft?
    struct Draft: Identifiable {
        let id = UUID()
        let result: ImageAnnotation.Result
    }
    /// The conversation's images in reading order, asked for when one opens.
    @ObservationIgnored var gallery: @MainActor () -> [String] = { [] }

    func show(_ image: UIImage, url: String, annotating: Bool = false) {
        Haptics.selection()
        let urls = gallery()
        item = Item(image: image, url: url, startAnnotating: annotating, urls: urls.contains(url) ? urls : [url])
    }
}

struct ImageLightboxView: View {
    let item: Lightbox.Item
    let dismiss: () -> Void
    /// Annotate & Edit: mark the image up and send it to the AI to change.
    /// Offered only where a chat can receive the result.
    var onEdit: (@MainActor (ImageAnnotation.Result) async throws -> Void)? = nil
    /// The annotator adds to a message being written rather than sending.
    var drafts = false

    @State private var annotating = false
    @State private var chromeHidden = false
    @State private var dragOffset: CGSize = .zero
    @State private var zoomed = false
    @State private var savedFlash = false
    @State private var saveError: String?
    @State private var index = 0
    @State private var images: [String: UIImage] = [:]
    /// Pages whose image is the full-size one.
    @State private var full: Set<String> = []
    /// How far the pages have moved under a sideways swipe.
    @State private var pageOffset: CGFloat = 0
    @State private var pageWidth: CGFloat = 0
    @Environment(AppModel.self) private var app: AppModel?
    @Environment(\.herdrComputer) private var computer
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    init(item: Lightbox.Item, dismiss: @escaping () -> Void, drafts: Bool = false,
         onEdit: (@MainActor (ImageAnnotation.Result) async throws -> Void)? = nil) {
        self.item = item
        self.dismiss = dismiss
        self.drafts = drafts
        self.onEdit = onEdit
        let urls = item.urls.isEmpty ? [item.url] : item.urls
        _index = State(initialValue: urls.firstIndex(of: item.url) ?? 0)
        _images = State(initialValue: [item.url: item.image])
    }

    /// Backdrop and image fade as the pull-down progresses.
    private var pullProgress: CGFloat { min(1, abs(dragOffset.height) / 260) }
    private var urls: [String] { item.urls.isEmpty ? [item.url] : item.urls }
    private var current: UIImage? { images[urls[index]] }
    private static let pageGap: CGFloat = 24

    var body: some View {
        ZStack {
            Color.black
                .opacity(1 - Double(pullProgress) * 0.85)
                .ignoresSafeArea()
                .onTapGesture { withAnimation(Motion.snappy) { chromeHidden.toggle() } }

            if annotating, let onEdit, let current {
                ImageAnnotateView(image: current, onCancel: {
                    withAnimation(Motion.snappy) { annotating = false }
                }, onApply: onEdit, drafting: drafts)
                .transition(.opacity)
                .zIndex(1)
            } else {
                pager.ignoresSafeArea()

                chrome
                    .opacity(chromeHidden || zoomed || pullProgress > 0.05 ? 0 : 1)
                    .animation(Motion.snappy, value: chromeHidden)
                    .animation(Motion.snappy, value: zoomed)
            }
        }
        .statusBarHidden(chromeHidden)
        .onAppear { if item.startAnnotating, onEdit != nil { annotating = true } }
        .alert("Couldn't save", isPresented: Binding(get: { saveError != nil }, set: { if !$0 { saveError = nil } })) {
            Button("OK", role: .cancel) {}
        } message: { Text(saveError ?? "") }
    }

    /// The open image with its neighbours on either side, a swipe away.
    private var pager: some View {
        GeometryReader { geo in
            let step = geo.size.width + Self.pageGap
            ZStack {
                ForEach(neighbours, id: \.self) { i in
                    page(i)
                        .offset(x: CGFloat(i - index) * step + pageOffset)
                        .task(id: urls[i]) { await load(urls[i]) }
                }
            }
            .onAppear { [width = geo.size.width] in pageWidth = width }
            .onChange(of: geo.size.width) { _, w in pageWidth = w }
        }
    }

    private var neighbours: [Int] { Array(max(0, index - 1)...min(urls.count - 1, index + 1)) }

    @ViewBuilder private func page(_ i: Int) -> some View {
        if let image = images[urls[i]] {
            if i == index {
                ZoomableImage(image: image, zoomed: $zoomed, dragOffset: $dragOffset,
                              onPageDrag: urls.count > 1 ? { pageDrag($0) } : nil, onPageEnd: { pageEnd($0, $1, $2) }) {
                    dismiss()
                }
                .scaleEffect(1 - pullProgress * 0.18)
                .offset(dragOffset)
                .id(urls[i])
            } else {
                Image(uiImage: image).resizable().aspectRatio(contentMode: .fit)
            }
        } else {
            ProgressView().tint(.white).frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    /// The chat hands over the image at its drawn size: the page shows
    /// that at once, then the picture as sent, for zooming and saving.
    private func load(_ url: String) async {
        guard !full.contains(url) else { return }
        let targetAPI = app?.api(on: computer)
        let scope = targetAPI?.scope ?? computer ?? app?.pairing?.id
        if images[url] == nil, let shown = ImageCache.shared.cached(url, scope: scope) { images[url] = shown }
        guard let image = await ImageCache.shared.fullImage(for: url, api: targetAPI) else { return }
        images[url] = image
        full.insert(url)
    }

    /// Follows the finger, with resistance past the first and last image.
    private func pageDrag(_ dx: CGFloat) {
        let edge = (dx > 0 && index == 0) || (dx < 0 && index == urls.count - 1)
        pageOffset = edge ? dx * 0.3 : dx
    }

    /// A quarter of the way across, or a flick, turns the page.
    private func pageEnd(_ dx: CGFloat, _ projected: CGFloat, _ velocity: CGFloat) {
        let width = max(pageWidth, 1)
        var dir = 0
        if dx < -width / 4 || projected < -width / 2 { dir = 1 }
        if dx > width / 4 || projected > width / 2 { dir = -1 }
        guard dir != 0, urls.indices.contains(index + dir) else {
            withAnimation(reduceMotion ? .easeOut(duration: 0.15) : Motion.interactive) { pageOffset = 0 }
            return
        }
        Haptics.selection()
        let step = width + Self.pageGap
        let startOffset = pageOffset + CGFloat(dir) * step
        var t = Transaction()
        t.disablesAnimations = true
        withTransaction(t) {
            index += dir
            pageOffset = startOffset
        }
        let remaining = max(abs(startOffset), 1)
        let initialVel = max(0, min(14, abs(velocity) / remaining))
        let spring: Animation = reduceMotion
            ? .easeOut(duration: 0.15)
            : .interpolatingSpring(mass: 1.0, stiffness: 320, damping: 34, initialVelocity: initialVel)
        withAnimation(spring) {
            pageOffset = 0
        }
    }

    private var chrome: some View {
        VStack {
            HStack {
                circleButton("xmark") { dismiss() }
                Spacer()
                if onEdit != nil, current != nil {
                    circleButton("pencil.and.outline") {
                        Haptics.selection()
                        withAnimation(Motion.snappy) { annotating = true }
                    }
                    .accessibilityLabel("Annotate and edit")
                }
                if let current {
                    ShareLink(item: Image(uiImage: current), preview: SharePreview("Image", image: Image(uiImage: current))) {
                        chromeGlyph("square.and.arrow.up")
                    }
                    .buttonStyle(.pressable)
                    circleButton(savedFlash ? "checkmark" : "arrow.down.to.line") { save(current) }
                        .contentTransition(.symbolEffect(.replace))
                }
            }
            .overlay {
                if urls.count > 1 {
                    Text("\(index + 1) / \(urls.count)")
                        .font(.footnote.weight(.semibold).monospacedDigit())
                        .foregroundStyle(.white)
                        .contentTransition(.numericText())
                        .animation(Motion.snappy, value: index)
                        .padding(.horizontal, 12)
                        .frame(height: 32)
                        .floatingChrome(Capsule())
                        .environment(\.colorScheme, .dark)
                        .accessibilityLabel("Image \(index + 1) of \(urls.count)")
                }
            }
            .padding(.horizontal, Theme.Spacing.gutter)
            .padding(.top, 4)
            Spacer()
        }
    }

    private func circleButton(_ symbol: String, action: @escaping () -> Void) -> some View {
        Button(action: action) { chromeGlyph(symbol) }
            .buttonStyle(.pressable)
    }

    private func chromeGlyph(_ symbol: String) -> some View {
        Image(systemName: symbol)
            .font(.body.weight(.semibold))
            .foregroundStyle(.white)
            .frame(width: 40, height: 40)
            .contentShape(Circle())
            .floatingChrome(Circle())
            .environment(\.colorScheme, .dark)
    }

    private func save(_ image: UIImage) {
        Task {
            let status = await PHPhotoLibrary.requestAuthorization(for: .addOnly)
            guard status == .authorized || status == .limited else {
                saveError = String(localized: "Allow Alma to add photos in Settings to save images.")
                return
            }
            guard let data = image.pngData() else {
                saveError = String(localized: "This image couldn't be encoded.")
                return
            }
            do {
                try await Self.addToLibrary(data)
                Haptics.notify(.success)
                withAnimation(Motion.snappy) { savedFlash = true }
                try? await Task.sleep(for: .seconds(1.6))
                withAnimation(Motion.snappy) { savedFlash = false }
            } catch {
                Haptics.notify(.error)
                saveError = error.localizedDescription
            }
        }
    }

    /// PhotoKit runs the change block on its own queue, so the block must
    /// not inherit the view's main-actor isolation (it traps under Swift 6
    /// if it does). Hop off the main actor before building it.
    nonisolated private static func addToLibrary(_ data: Data) async throws {
        try await Task.detached {
            try await PHPhotoLibrary.shared().performChanges {
                PHAssetCreationRequest.forAsset().addResource(with: .photo, data: data, options: nil)
            }
        }.value
    }
}

// MARK: - Zoom + pan + pull-to-dismiss

private struct ZoomableImage: View {
    let image: UIImage
    @Binding var zoomed: Bool
    @Binding var dragOffset: CGSize
    /// A sideways swipe at rest pages instead of pulling: its translation
    /// while it moves, then its translation, projected end, and horizontal velocity.
    var onPageDrag: ((CGFloat) -> Void)? = nil
    var onPageEnd: ((CGFloat, CGFloat, CGFloat) -> Void)? = nil
    let dismiss: () -> Void

    @State private var scale: CGFloat = 1
    @State private var lastScale: CGFloat = 1
    @State private var pan: CGSize = .zero
    @State private var lastPan: CGSize = .zero
    @State private var anchor: UnitPoint = .center
    /// Whether the drag under way pages sideways, decided by its first move.
    @State private var paging: Bool?
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private let minScale: CGFloat = 1
    private let maxScale: CGFloat = 4

    var body: some View {
        GeometryReader { geo in
            let fitted = fittedSize(in: geo.size)
            Image(uiImage: image)
                .resizable()
                .aspectRatio(contentMode: .fit)
                .frame(width: fitted.width, height: fitted.height)
                .scaleEffect(scale, anchor: anchor)
                .offset(pan)
                .frame(width: geo.size.width, height: geo.size.height)
                .contentShape(Rectangle())
                .gesture(magnify(in: geo.size, fitted: fitted))
                .simultaneousGesture(drag(in: geo.size, fitted: fitted))
                .onTapGesture(count: 2) { location in doubleTap(at: location, in: geo.size, fitted: fitted) }
        }
    }

    private func fittedSize(in bounds: CGSize) -> CGSize {
        guard image.size.width > 0, image.size.height > 0 else { return bounds }
        let ratio = min(bounds.width / image.size.width, bounds.height / image.size.height)
        return CGSize(width: image.size.width * ratio, height: image.size.height * ratio)
    }

    private func magnify(in bounds: CGSize, fitted: CGSize) -> some Gesture {
        MagnifyGesture(minimumScaleDelta: 0.01)
            .onChanged { value in
                if lastScale == 1 && scale == 1 {
                    // Zoom towards the fingers, expressed in the image's own frame.
                    let origin = CGPoint(x: (bounds.width - fitted.width) / 2, y: (bounds.height - fitted.height) / 2)
                    anchor = UnitPoint(x: ((value.startLocation.x - origin.x) / fitted.width).clamped(0, 1),
                                       y: ((value.startLocation.y - origin.y) / fitted.height).clamped(0, 1))
                }
                scale = (lastScale * value.magnification).clamped(minScale * 0.7, maxScale * 1.3)
                zoomed = scale > 1.02
            }
            .onEnded { _ in
                withAnimation(Motion.settle) {
                    scale = scale.clamped(minScale, maxScale)
                    if scale <= 1.02 { scale = 1; pan = .zero; anchor = .center }
                    pan = clampedPan(pan, in: bounds, fitted: fitted)
                }
                lastScale = scale
                lastPan = pan
                zoomed = scale > 1
            }
    }

    private func drag(in bounds: CGSize, fitted: CGSize) -> some Gesture {
        // Global space: the image itself moves and shrinks under the finger
        // during a pull, so a local translation would chase its own offset
        // and shake.
        DragGesture(minimumDistance: 6, coordinateSpace: .global)
            .onChanged { value in
                if scale > 1 {
                    pan = CGSize(width: lastPan.width + value.translation.width, height: lastPan.height + value.translation.height)
                } else if paging ?? startPaging(value.translation), let onPageDrag {
                    onPageDrag(value.translation.width)
                } else {
                    // Pull-down: the image follows the finger, the backdrop thins.
                    dragOffset = CGSize(width: value.translation.width * 0.4, height: value.translation.height)
                }
            }
            .onEnded { value in
                defer { paging = nil }
                if scale > 1 {
                    withAnimation(Motion.settle) { pan = clampedPan(pan, in: bounds, fitted: fitted) }
                    lastPan = pan
                } else if paging == true {
                    onPageEnd?(value.translation.width, value.predictedEndTranslation.width, value.velocity.width)
                } else {
                    // Where the finger is heading matters more than where it is.
                    let projected = value.predictedEndTranslation.height
                    if abs(value.translation.height) > 120 || abs(projected) > 260 {
                        Haptics.impact(.light)
                        dismiss()
                    } else {
                        withAnimation(reduceMotion ? .easeOut(duration: 0.15) : Motion.bouncy) { dragOffset = .zero }
                    }
                }
            }
    }

    private func startPaging(_ t: CGSize) -> Bool {
        let sideways = onPageDrag != nil && abs(t.width) > abs(t.height)
        paging = sideways
        return sideways
    }

    private func doubleTap(at location: CGPoint, in bounds: CGSize, fitted: CGSize) {
        Haptics.selection()
        withAnimation(reduceMotion ? .easeOut(duration: 0.15) : Motion.settle) {
            if scale > 1 {
                scale = 1; pan = .zero; anchor = .center
            } else {
                let origin = CGPoint(x: (bounds.width - fitted.width) / 2, y: (bounds.height - fitted.height) / 2)
                anchor = UnitPoint(x: ((location.x - origin.x) / fitted.width).clamped(0, 1),
                                   y: ((location.y - origin.y) / fitted.height).clamped(0, 1))
                scale = 2.5
                pan = .zero
            }
        }
        lastScale = scale
        lastPan = pan
        zoomed = scale > 1
    }

    /// Keep the scaled image covering the viewport; never let it drift off
    /// into empty space.
    private func clampedPan(_ p: CGSize, in bounds: CGSize, fitted: CGSize) -> CGSize {
        let scaledW = fitted.width * scale, scaledH = fitted.height * scale
        // The anchor shifts where the scaled image sits; account for it.
        let left = (bounds.width - fitted.width) / 2 - (anchor.x * fitted.width) * (scale - 1)
        let top = (bounds.height - fitted.height) / 2 - (anchor.y * fitted.height) * (scale - 1)
        var out = p
        if scaledW <= bounds.width {
            out.width = (bounds.width - scaledW) / 2 - left
        } else {
            out.width = out.width.clamped(bounds.width - scaledW - left, -left)
        }
        if scaledH <= bounds.height {
            out.height = (bounds.height - scaledH) / 2 - top
        } else {
            out.height = out.height.clamped(bounds.height - scaledH - top, -top)
        }
        return out
    }
}

private extension CGFloat {
    func clamped(_ lo: CGFloat, _ hi: CGFloat) -> CGFloat { Swift.min(Swift.max(self, lo), hi) }
}
