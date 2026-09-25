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
    @FocusState private var typingFocused: Bool

    var body: some View {
        VStack(spacing: 0) {
            addressBar
            Divider().overlay(Theme.Surface.separator)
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
                        if focused { address = live.url } else { address = live.url }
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
    /// until then (and again whenever the peer connection goes away).
    @ViewBuilder private var page: some View {
        let aspect = live.frameSize.width > 0 && live.frameSize.height > 0
            ? live.frameSize.width / live.frameSize.height
            : (live.frame.map { $0.size.width / max($0.size.height, 1) } ?? 4 / 3)
        ZStack {
            if let frame = live.frame, !live.rtcActive {
                Image(uiImage: frame)
                    .resizable()
                    .aspectRatio(contentMode: .fit)
            }
            if let track = live.videoTrack {
                RTCVideoSurface(track: track) { live.videoReady = true }
                    .opacity(live.rtcActive ? 1 : 0)
            }
        }
        .aspectRatio(aspect, contentMode: .fit)
        .frame(maxWidth: .infinity)
        .overlay {
            GeometryReader { geo in
                PageTouchSurface(size: geo.size, pageSize: live.frameSize) { event in
                    switch event {
                    case .tap(let p):
                        Haptics.impact(.light)
                        live.tap(at: p)
                    case .scroll(let at, let by):
                        live.scroll(at: at, by: by)
                    }
                }
            }
        }
        .background(Theme.Surface.background)
        .transaction { $0.animation = nil }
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

/// Turns finger gestures over the streamed page into page-coordinate events.
/// A tap clicks where it landed; a drag scrolls the page under the finger.
private struct PageTouchSurface: View {
    enum Event {
        case tap(CGPoint)
        case scroll(at: CGPoint, by: CGVector)
    }

    let size: CGSize
    let pageSize: CGSize
    let onEvent: (Event) -> Void

    @State private var lastTranslation: CGSize = .zero

    private var scale: CGFloat {
        guard size.width > 0, pageSize.width > 0 else { return 1 }
        return pageSize.width / size.width
    }

    private func pagePoint(_ p: CGPoint) -> CGPoint {
        CGPoint(x: min(max(p.x, 0), size.width) * scale, y: min(max(p.y, 0), size.height) * scale)
    }

    var body: some View {
        Color.clear
            .contentShape(Rectangle())
            .gesture(
                SpatialTapGesture()
                    .onEnded { onEvent(.tap(pagePoint($0.location))) }
            )
            .gesture(
                DragGesture(minimumDistance: 6, coordinateSpace: .local)
                    .onChanged { g in
                        let dx = g.translation.width - lastTranslation.width
                        let dy = g.translation.height - lastTranslation.height
                        lastTranslation = g.translation
                        // Dragging the page down means scrolling up.
                        onEvent(.scroll(at: pagePoint(g.startLocation), by: CGVector(dx: -dx * scale, dy: -dy * scale)))
                    }
                    .onEnded { _ in lastTranslation = .zero }
            )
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
