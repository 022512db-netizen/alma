// The Browser tab of the workspace sheet: the Mac's sidebar browser, live.
// An address bar on top, the streamed page in the middle (tap and drag
// land on the real page), and a small keyboard bar at the bottom for
// typing into whatever field the last tap focused.

import SwiftUI
import UIKit
import WebRTC

struct BrowserLiveView: View {
    let ws: WorkspaceModel
    private var live: BrowserLiveModel { ws.browser }

    @State private var address = ""
    @State private var editingAddress = false
    @State private var typed = ""
    @FocusState private var addressFocused: Bool
    /// Set by "+": focus the address bar when the new tab becomes active.
    @State private var focusOnNextTab = false
    @FocusState private var typingFocused: Bool
    /// The local magnification of the streamed page (see `page`).
    @State private var zoom = PageZoom()

    var body: some View {
        VStack(spacing: 0) {
            addressBar
            Divider().overlay(Theme.Surface.separator)
            if !live.tabs.isEmpty {
                WorkspaceTabStrip(
                    tabs: live.tabs.map { StripTab(id: $0.id, title: $0.label, symbol: $0.url.isEmpty ? "plus.square" : "globe", agent: $0.agent, busy: $0.loading) },
                    activeId: live.activeTabId,
                    onSelect: { live.viewTab($0) },
                    onClose: { live.closeTab($0) },
                    onAdd: {
                        live.newTab()
                        focusOnNextTab = true
                    }
                )
                Divider().overlay(Theme.Surface.separator)
            }
            ZStack(alignment: .top) {
                Theme.Surface.grouped.ignoresSafeArea()
                content
                if live.loading { LoadingHairline().frame(height: 2) }
            }
        }
        .safeAreaInset(edge: .bottom, spacing: 0) {
            if live.bound { typingBar }
        }
        .onAppear { live.connect(threadId: ws.threadId) }
        .onDisappear { live.disconnect() }
        .onChange(of: live.url) { _, u in if !editingAddress { address = u } }
        // A tab switch replaces whatever was being typed: the field is the
        // new tab's address, even mid-edit.
        .onChange(of: live.activeTabId) { _, _ in
            address = live.url
            // The "+" tab is on screen: put the caret in the address bar once
            // the page area has settled (the unbound tab removes the typing
            // bar, and a focus set in the same pass as that removal is lost).
            guard focusOnNextTab else { return }
            focusOnNextTab = false
            Task { @MainActor in
                try? await Task.sleep(for: .milliseconds(250))
                addressFocused = true
            }
        }
    }

    // MARK: - Address bar

    private var addressBar: some View {
        HStack(spacing: 6) {
            Button { Haptics.selection(); live.back() } label: { Image(systemName: "chevron.left") }
                .buttonStyle(.navGlyph)
                .disabled(!live.bound)
            Button { Haptics.selection(); live.forward() } label: { Image(systemName: "chevron.right") }
                .buttonStyle(.navGlyph)
                .disabled(!live.bound)

            HStack(spacing: 6) {
                Image(systemName: live.url.hasPrefix("https://") ? "lock.fill" : "globe")
                    .font(.caption)
                    .foregroundStyle(Theme.Text.tertiary)
                TextField("Search or enter address", text: $address)
                    .font(.subheadline)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .keyboardType(.webSearch)
                    .submitLabel(.go)
                    .focused($addressFocused)
                    .onSubmit {
                        editingAddress = false
                        Haptics.impact(.light)
                        live.navigate(address)
                    }
                    .onChange(of: addressFocused) { _, focused in
                        editingAddress = focused
                        address = live.url
                    }
                if editingAddress, !address.isEmpty {
                    Button { address = "" } label: {
                        Image(systemName: "xmark.circle.fill").foregroundStyle(Theme.Text.tertiary)
                    }
                    .buttonStyle(.plain)
                }
            }
            .padding(.horizontal, 12)
            .frame(height: 36)
            .background(Theme.Surface.composer, in: Capsule())
            .overlay {
                // The host, centred, while the field isn't being edited.
                if !editingAddress {
                    Text(live.url.isEmpty ? "Search or enter address" : live.host)
                        .font(.subheadline)
                        .foregroundStyle(live.url.isEmpty ? Theme.Text.tertiary : Theme.Text.primary)
                        .lineLimit(1)
                        .padding(.horizontal, 28)
                        .frame(maxWidth: .infinity)
                        .background(Theme.Surface.composer, in: Capsule())
                        .contentShape(Capsule())
                        .onTapGesture { addressFocused = true }
                        .allowsHitTesting(true)
                }
            }

            Button {
                Haptics.selection()
                if live.loading { live.key("Escape") } else { live.reload() }
            } label: { Image(systemName: live.loading ? "xmark" : "arrow.clockwise") }
                .buttonStyle(.navGlyph)
                .disabled(!live.bound)
        }
        .padding(.horizontal, Theme.Spacing.gutter)
        .padding(.vertical, 8)
        .background(Theme.Surface.background)
    }

    // MARK: - Page

    @ViewBuilder private var content: some View {
        if !live.connected, let err = live.lastError, live.frame == nil {
            ContentUnavailableView {
                Label("Couldn't reach the Mac", systemImage: "wifi.exclamationmark")
            } description: { Text(err) } actions: {
                Button("Try Again") { live.connect(threadId: ws.threadId) }
            }
        } else if !live.bound, live.activeTabIsBlank {
            ContentUnavailableView {
                Label("New Tab", systemImage: "plus.square")
            } description: {
                Text("Enter an address above to open it in this tab on your Mac.")
            }
        } else if !live.bound, live.activeTab != nil {
            // The tab exists on the Mac but its page is still mounting.
            ProgressView()
        } else if !live.bound {
            ContentUnavailableView {
                Label("Browser is closed", systemImage: "safari")
            } description: {
                Text("Enter an address above to open it in Alma's browser on your Mac, or wait for Alma to browse.")
            }
        } else if live.frame != nil || live.videoTrack != nil {
            ScrollView([.vertical], showsIndicators: false) {
                page
            }
            .scrollDisabled(true)
        } else {
            ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    /// The page: the WebRTC video once it has drawn a frame, the last JPEG
    /// until then (and again whenever the peer connection goes away). A
    /// pinch magnifies it in place, the way Safari does, so small type is
    /// readable without asking the Mac to change anything: the box keeps
    /// the page's aspect ratio, the layers inside grow with the zoom and
    /// slide under it, and the box clips them.
    @ViewBuilder private var page: some View {
        let aspect = live.frameSize.width > 0 && live.frameSize.height > 0
            ? live.frameSize.width / live.frameSize.height
            : (live.frame.map { $0.size.width / max($0.size.height, 1) } ?? 4 / 3)
        Color.clear
            .aspectRatio(aspect, contentMode: .fit)
            .frame(maxWidth: .infinity)
            .overlay {
                GeometryReader { geo in
                    ZStack(alignment: .topLeading) {
                        pageLayers
                            .frame(width: geo.size.width * zoom.scale, height: geo.size.height * zoom.scale)
                            .offset(x: zoom.offset.width, y: zoom.offset.height)
                        PageTouchSurface(size: geo.size, pageSize: live.frameSize, zoom: $zoom) { event in
                            switch event {
                            case .tap(let p):
                                Haptics.impact(.light)
                                live.tap(at: p)
                            case .scroll(let at, let by):
                                live.scroll(at: at, by: by)
                            }
                        }
                    }
                    .onAppear { seedZoom(geo.size) }
                }
            }
            .clipped()
            .background(Theme.Surface.background)
            .transaction { $0.animation = nil }
    }

    /// The layers a zoom scales: the JPEG and the video, both filling the
    /// frame they are given (the frame already has the page's aspect).
    @ViewBuilder private var pageLayers: some View {
        ZStack {
            if let frame = live.frame, !live.rtcActive {
                Image(uiImage: frame)
                    .resizable()
            }
            if let track = live.videoTrack {
                RTCVideoSurface(track: track) { live.videoReady = true }
                    .opacity(live.rtcActive ? 1 : 0)
            }
        }
    }

    private func seedZoom(_ size: CGSize) {
        guard DevFlags.browserZoom > 1, zoom.scale == 1 else { return }
        let s = CGFloat(DevFlags.browserZoom)
        zoom = PageZoom(scale: s, offset: CGSize(width: size.width * (1 - s) / 2, height: size.height * (1 - s) / 2))
    }

    // MARK: - Typing bar

    private var typingBar: some View {
        HStack(spacing: 8) {
            Button {
                Haptics.selection()
                live.key("Backspace")
            } label: { Image(systemName: "delete.left") }
                .buttonStyle(.navGlyph)

            TextField("Type into the page", text: $typed)
                .font(.subheadline)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .submitLabel(.send)
                .focused($typingFocused)
                .onSubmit { sendTyped() }
                .padding(.horizontal, 12)
                .frame(height: 36)
                .background(Theme.Surface.composer, in: Capsule())

            Button {
                Haptics.selection()
                if typed.isEmpty { live.key("Enter") } else { sendTyped() }
            } label: { Image(systemName: typed.isEmpty ? "return" : "arrow.up.circle.fill") }
                .buttonStyle(.navGlyph)
        }
        .padding(.horizontal, Theme.Spacing.gutter)
        .padding(.vertical, 8)
        .background(Theme.Surface.background)
        .overlay(alignment: .top) { Divider().overlay(Theme.Surface.separator) }
    }

    private func sendTyped() {
        let text = typed
        typed = ""
        guard !text.isEmpty else { return }
        Haptics.impact(.light)
        live.type(text)
    }
}

// MARK: - Video surface

/// A Metal-backed renderer for the Mac's video track. Reports the first
/// drawn frame so the JPEG underneath can be dropped without a black flash.
private struct RTCVideoSurface: UIViewRepresentable {
    let track: RTCVideoTrack
    let onFirstFrame: () -> Void

    func makeCoordinator() -> Coordinator { Coordinator(onFirstFrame: onFirstFrame) }

    func makeUIView(context: Context) -> RTCMTLVideoView {
        let v = RTCMTLVideoView(frame: .zero)
        v.videoContentMode = .scaleAspectFit
        v.backgroundColor = .clear
        v.delegate = context.coordinator
        track.add(v)
        context.coordinator.track = track
        return v
    }

    func updateUIView(_ v: RTCMTLVideoView, context: Context) {
        guard context.coordinator.track !== track else { return }
        context.coordinator.track?.remove(v)
        track.add(v)
        context.coordinator.track = track
        context.coordinator.reported = false
    }

    static func dismantleUIView(_ v: RTCMTLVideoView, coordinator: Coordinator) {
        coordinator.track?.remove(v)
        coordinator.track = nil
    }

    @MainActor final class Coordinator: NSObject, RTCVideoViewDelegate {
        var track: RTCVideoTrack?
        var reported = false
        let onFirstFrame: () -> Void

        init(onFirstFrame: @escaping () -> Void) { self.onFirstFrame = onFirstFrame }

        nonisolated func videoView(_ videoView: RTCVideoRenderer, didChangeVideoSize size: CGSize) {
            guard size.width > 0, size.height > 0 else { return }
            Task { @MainActor [weak self] in
                guard let self, !self.reported else { return }
                self.reported = true
                NSLog("[BrowserLive] video first frame %.0fx%.0f", size.width, size.height)
                self.onFirstFrame()
            }
        }
    }
}

// MARK: - Touch surface

/// How far the streamed page is magnified on the phone, and where its
/// top-left corner sits inside the box that shows it (box points, never
/// positive: the page always covers the box). Scale 1 with a zero offset
/// is the page as the Mac shows it.
struct PageZoom: Equatable {
    var scale: CGFloat = 1
    var offset: CGSize = .zero
}

/// Turns finger gestures over the streamed page into page-coordinate
/// events, and pinches into a local zoom. A tap clicks where it landed. A
/// one-finger drag scrolls the page under the finger; once the page is
/// zoomed in, it slides the zoomed view first and scrolls the page only
/// when the view has reached an edge. Two fingers pinch to zoom about
/// their midpoint, and moving them together slides the zoomed view the
/// same way (at 1× they scroll the page). UIKit recognizers, because
/// SwiftUI's magnification gesture reports no midpoint while it moves.
private struct PageTouchSurface: UIViewRepresentable {
    enum Event {
        case tap(CGPoint)
        case scroll(at: CGPoint, by: CGVector)
    }

    static let maxScale: CGFloat = 4

    let size: CGSize
    let pageSize: CGSize
    @Binding var zoom: PageZoom
    let onEvent: (Event) -> Void

    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeUIView(context: Context) -> UIView {
        let v = UIView(frame: .zero)
        v.backgroundColor = .clear
        v.isMultipleTouchEnabled = true
        let c = context.coordinator
        let tap = UITapGestureRecognizer(target: c, action: #selector(Coordinator.tap(_:)))
        let pan = UIPanGestureRecognizer(target: c, action: #selector(Coordinator.pan(_:)))
        pan.maximumNumberOfTouches = 1
        let pinch = UIPinchGestureRecognizer(target: c, action: #selector(Coordinator.pinch(_:)))
        for g in [tap, pan, pinch] as [UIGestureRecognizer] {
            g.delegate = c
            g.cancelsTouchesInView = false
            v.addGestureRecognizer(g)
        }
        return v
    }

    func updateUIView(_ v: UIView, context: Context) {
        let c = context.coordinator
        c.size = size
        c.pageSize = pageSize
        c.zoom = _zoom
        c.onEvent = onEvent
    }

    @MainActor final class Coordinator: NSObject, UIGestureRecognizerDelegate {
        var size: CGSize = .zero
        var pageSize: CGSize = .zero
        var zoom: Binding<PageZoom> = .constant(PageZoom())
        var onEvent: (Event) -> Void = { _ in }

        private var lastPan: CGPoint = .zero
        private var pinching = false
        private var pinchStartScale: CGFloat = 1
        /// The page-fraction point (0…1 of the box at 1×) under the pinch
        /// midpoint when it began: it stays under the fingers.
        private var pinchAnchor: CGPoint = .zero
        private var pinchLeftover: CGSize = .zero

        /// Box points per page pixel, the other way round.
        private var pageScale: CGFloat {
            guard size.width > 0, pageSize.width > 0 else { return 1 }
            return pageSize.width / size.width
        }

        /// The page pixel under a box point, through the zoom.
        private func pagePoint(_ p: CGPoint) -> CGPoint {
            let z = zoom.wrappedValue
            let x = (min(max(p.x, 0), size.width) - z.offset.width) / z.scale
            let y = (min(max(p.y, 0), size.height) - z.offset.height) / z.scale
            return CGPoint(x: min(max(x, 0), size.width) * pageScale, y: min(max(y, 0), size.height) * pageScale)
        }

        private func clamp(_ offset: CGSize, scale: CGFloat) -> CGSize {
            CGSize(width: min(0, max(size.width * (1 - scale), offset.width)),
                   height: min(0, max(size.height * (1 - scale), offset.height)))
        }

        /// Slide the zoomed view by `d`; whatever it cannot take (the view
        /// is at an edge, or not zoomed) scrolls the page instead.
        private func slide(by d: CGSize, at p: CGPoint) {
            var z = zoom.wrappedValue
            let wanted = CGSize(width: z.offset.width + d.width, height: z.offset.height + d.height)
            let taken = clamp(wanted, scale: z.scale)
            let left = CGSize(width: wanted.width - taken.width, height: wanted.height - taken.height)
            if taken != z.offset {
                z.offset = taken
                zoom.wrappedValue = z
            }
            if abs(left.width) > 0.01 || abs(left.height) > 0.01 {
                // Dragging the page down means scrolling up; a box point is
                // 1/scale of a page point when zoomed.
                onEvent(.scroll(at: pagePoint(p), by: CGVector(dx: -left.width / z.scale * pageScale, dy: -left.height / z.scale * pageScale)))
            }
        }

        @objc func tap(_ g: UITapGestureRecognizer) {
            guard g.state == .ended, !pinching else { return }
            onEvent(.tap(pagePoint(g.location(in: g.view))))
        }

        @objc func pan(_ g: UIPanGestureRecognizer) {
            let t = g.translation(in: g.view)
            switch g.state {
            case .began:
                lastPan = t
            case .changed:
                // While two fingers are down the pinch owns the movement.
                guard !pinching else { lastPan = t; return }
                let d = CGSize(width: t.x - lastPan.x, height: t.y - lastPan.y)
                lastPan = t
                slide(by: d, at: g.location(in: g.view))
            default:
                lastPan = .zero
            }
        }

        @objc func pinch(_ g: UIPinchGestureRecognizer) {
            let mid = g.location(in: g.view)
            switch g.state {
            case .began:
                pinching = true
                let z = zoom.wrappedValue
                pinchStartScale = z.scale
                pinchAnchor = CGPoint(x: (mid.x - z.offset.width) / z.scale, y: (mid.y - z.offset.height) / z.scale)
                pinchLeftover = .zero
            case .changed:
                let scale = min(max(pinchStartScale * g.scale, 1), PageTouchSurface.maxScale)
                // Keep the anchor under the midpoint: offset = mid − anchor·scale.
                let wanted = CGSize(width: mid.x - pinchAnchor.x * scale, height: mid.y - pinchAnchor.y * scale)
                let taken = clamp(wanted, scale: scale)
                zoom.wrappedValue = PageZoom(scale: scale, offset: taken)
                // Movement the view could not take (at 1×, all of it)
                // scrolls the page, as a growing leftover measured since
                // the pinch began.
                let left = CGSize(width: wanted.width - taken.width, height: wanted.height - taken.height)
                let d = CGSize(width: left.width - pinchLeftover.width, height: left.height - pinchLeftover.height)
                pinchLeftover = left
                if abs(d.width) > 0.01 || abs(d.height) > 0.01 {
                    onEvent(.scroll(at: pagePoint(mid), by: CGVector(dx: -d.width / scale * pageScale, dy: -d.height / scale * pageScale)))
                }
            default:
                pinching = false
                var z = zoom.wrappedValue
                if z.scale < 1.03 {
                    z = PageZoom()
                    zoom.wrappedValue = z
                }
                if z.scale > 1 { Haptics.selection() }
            }
        }

        /// Our own tap, pan and pinch run together. Anything above that
        /// wants these touches, the sheet's drag-to-dismiss above all,
        /// must wait for ours to fail: otherwise a finger scrolling the
        /// page dragged the whole sheet up and down along with it.
        func gestureRecognizer(_ g: UIGestureRecognizer, shouldRecognizeSimultaneouslyWith other: UIGestureRecognizer) -> Bool { other.view === g.view }
        func gestureRecognizer(_ g: UIGestureRecognizer, shouldBeRequiredToFailBy other: UIGestureRecognizer) -> Bool { other.view !== g.view }
    }
}

/// A thin sweeping line while the page loads.
private struct LoadingHairline: View {
    @State private var phase: CGFloat = -0.4

    var body: some View {
        GeometryReader { geo in
            Capsule()
                .fill(Theme.accent)
                .frame(width: geo.size.width * 0.35)
                .offset(x: geo.size.width * phase)
                .onAppear {
                    withAnimation(.linear(duration: 1.1).repeatForever(autoreverses: false)) { phase = 1.05 }
                }
        }
        .clipped()
    }
}

// MARK: - Button style

private struct NavGlyphStyle: ButtonStyle {
    @Environment(\.isEnabled) private var enabled

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.body.weight(.medium))
            .foregroundStyle(enabled ? Theme.Text.primary : Theme.Text.tertiary)
            .frame(width: 36, height: 36)
            .contentShape(Rectangle())
            .opacity(configuration.isPressed ? 0.5 : 1)
    }
}

private extension ButtonStyle where Self == NavGlyphStyle {
    static var navGlyph: NavGlyphStyle { NavGlyphStyle() }
}
