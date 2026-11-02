// The Screen tab of the workspace sheet: the Mac's desktop, live, with
// the phone driving it. A thin status line on top, the picture in the
// middle (tap clicks, hold right-clicks, drag scrolls, pinch zooms the
// view locally), and a keyboard bar at the bottom: a row of keys the
// software keyboard lacks, then a field whose keys go straight to
// whatever has focus.

import SwiftUI
import UIKit
import WebRTC

struct ScreenLiveView: View {
    let live: ScreenLiveModel

    @State private var zoom = PageZoom()
    /// The same screen filling the phone, free to turn with it.
    @State private var fullScreen = false
    /// Tap the status line: codec, frame rate and path instead of just the rate.
    @State private var linkDetail = false

    var body: some View {
        VStack(spacing: 0) {
            statusLine
            Divider().overlay(Theme.Surface.separator)
            ZStack {
                Theme.Surface.grouped.ignoresSafeArea()
                content
            }
        }
        .safeAreaInset(edge: .bottom, spacing: 0) {
            if live.bound { ScreenKeyboardBar(live: live) }
        }
        .fullScreenCover(isPresented: $fullScreen) {
            ScreenFullView(live: live) { fullScreen = false }
        }
        .onAppear {
            live.retain()
            #if DEBUG
            if DevFlags.dictationSample, !DevFlags.screenFull {
                Task { @MainActor in
                    try? await Task.sleep(for: .milliseconds(2500))
                    live.dictation.startSample()
                }
            }
            if DevFlags.clipboardSample {
                Task { @MainActor in
                    try? await Task.sleep(for: .milliseconds(3000))
                    live.debugReceive(["type": "clipboard", "text": "Copied on the Mac, now on the phone"])
                }
            }
            #endif
        }
        .onDisappear { live.release() }
    }

    // MARK: - Status

    private var statusLine: some View {
        HStack(spacing: 8) {
            Circle()
                .fill(live.bound ? Theme.accent : Theme.Text.tertiary)
                .frame(width: 6, height: 6)
            Text(statusText)
                .font(.footnote)
                .foregroundStyle(live.clipboardNotice ? Theme.Text.primary : Theme.Text.secondary)
                .lineLimit(1)
                .contentTransition(.opacity)
                .animation(Motion.snappy, value: live.clipboardNotice)
                .contentShape(Rectangle())
                .onTapGesture {
                    guard live.link != nil else { return }
                    Haptics.selection()
                    withAnimation(Motion.snappy) { linkDetail.toggle() }
                }
                .accessibilityAddTraits(live.link != nil ? .isButton : [])
            Spacer(minLength: 0)
            if live.displays.count > 1 {
                ScreenDisplayMenu(live: live)
            }
            if zoom.scale > 1 {
                Button {
                    Haptics.selection()
                    withAnimation(Motion.snappy) { zoom = PageZoom() }
                } label: {
                    Text("1×").font(.footnote.weight(.medium))
                }
                .buttonStyle(.plain)
                .foregroundStyle(Theme.Text.primary)
            }
            if live.hasPicture {
                Button {
                    Haptics.selection()
                    fullScreen = true
                } label: {
                    Image(systemName: "arrow.up.left.and.arrow.down.right")
                        .font(.footnote.weight(.medium))
                        .foregroundStyle(Theme.Text.primary)
                        .frame(width: 28, height: 28)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Full screen")
            }
        }
        .padding(.horizontal, Theme.Spacing.gutter)
        .frame(height: 36)
        .background(Theme.Surface.background)
    }

    private var statusText: String {
        if !live.connected { return live.lastError ?? "Connecting…" }
        guard live.bound else { return live.lastError ?? "No display" }
        if live.clipboardNotice { return "Copied from the computer" }
        return live.pictureStatus(detail: linkDetail)
    }

    // MARK: - Picture

    @ViewBuilder private var content: some View {
        if !live.connected, let err = live.lastError, live.frame == nil {
            ContentUnavailableView {
                Label("Couldn't reach the computer", systemImage: "wifi.exclamationmark")
            } description: { Text(err) } actions: {
                Button("Try Again") { live.reconnect() }
            }
        } else if live.connected, !live.bound, let err = live.lastError {
            ContentUnavailableView {
                Label("Screen unavailable", systemImage: "display.trianglebadge.exclamationmark")
            } description: { Text(err) }
        } else if live.connected, !live.hasPicture, let err = live.lastError {
            // Streaming began but no picture came: say why, not spin.
            ContentUnavailableView {
                Label("No picture yet", systemImage: "display.trianglebadge.exclamationmark")
            } description: { Text(err) } actions: {
                Button("Try Again") { live.reconnect() }
            }
        } else if live.hasPicture {
            stage
        } else {
            ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    private var stage: some View {
        ScreenStage(live: live, zoom: $zoom)
            .onAppear { seedZoom() }
    }

    private func seedZoom() {
        guard DevFlags.browserZoom > 1, zoom.scale == 1 else { return }
        zoom = PageZoom(scale: CGFloat(DevFlags.browserZoom), offset: .zero)
    }
}

// MARK: - Display picker

/// Which of the computer's monitors to show, when it has more than one.
struct ScreenDisplayMenu: View {
    let live: ScreenLiveModel
    var side: CGFloat = 28

    var body: some View {
        Menu {
            Picker("Display", selection: Binding(
                get: { live.displayId ?? live.displays.first(where: \.primary)?.id ?? -1 },
                set: { id in
                    Haptics.selection()
                    live.choose(display: id)
                }
            )) {
                ForEach(live.displays) { d in
                    VStack {
                        Text(d.name)
                        if d.width > 0 { Text(verbatim: "\(d.width) × \(d.height)") }
                    }
                    .tag(d.id)
                }
            }
            .pickerStyle(.inline)
        } label: {
            Image(systemName: "display.2")
                .font(.footnote.weight(.medium))
                .foregroundStyle(Theme.Text.primary)
                .frame(width: side, height: side)
                .contentShape(Rectangle())
        }
        .accessibilityLabel("Display")
    }
}

// MARK: - Keyboard bar

/// The computer's desktop in a sheet of its own: from the button beside
/// Settings on the chats list, and from an agent pane's menu.
struct ComputerSheet: View {
    let live: ScreenLiveModel
    let done: () -> Void

    var body: some View {
        NavigationStack {
            ScreenLiveView(live: live)
                .navigationTitle("Computer")
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .confirmationAction) {
                        Button("Done", action: done)
                    }
                }
        }
        .presentationDragIndicator(.visible)
    }
}

/// A row of keys the software keyboard lacks, then a field whose keys go
/// straight to whatever has focus on the computer. Shared by the Screen tab and the
/// full-screen page.
struct ScreenKeyboardBar: View {
    let live: ScreenLiveModel

    @State private var typingFocused = false

    private static let keys: [(label: String, symbol: String?, key: String)] = [
        ("esc", nil, "Escape"),
        ("tab", nil, "Tab"),
        ("", "arrow.up", "up"),
        ("", "arrow.down", "down"),
        ("", "arrow.left", "left"),
        ("", "arrow.right", "right"),
        ("⌘ space", nil, "cmd+space"),
        ("⌘ tab", nil, "cmd+tab"),
        ("⌘ C", nil, "cmd+c"),
        ("⌘ V", nil, "cmd+v"),
        ("⌘ Z", nil, "cmd+z"),
        ("⌘ W", nil, "cmd+w"),
    ]

    var body: some View {
        VStack(spacing: 0) {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 6) {
                    ScreenPasteButton(live: live)
                    ForEach(Self.keys, id: \.key) { k in
                        Button {
                            Haptics.selection()
                            live.key(k.key)
                        } label: {
                            Group {
                                if let s = k.symbol { Image(systemName: s) } else { Text(k.label) }
                            }
                            .font(.footnote.weight(.medium))
                            .foregroundStyle(Theme.Text.primary)
                            .frame(minWidth: 34)
                            .frame(height: 30)
                            .padding(.horizontal, 8)
                            .background(Theme.Surface.composer, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                        }
                        .buttonStyle(.pressable)
                    }
                }
                .padding(.horizontal, Theme.Spacing.gutter)
                .padding(.top, 8)
                .padding(.bottom, 2)
            }

            // While dictating, the words take the row the field had.
            ZStack {
                HStack(spacing: 8) {
                    Button {
                        Haptics.selection()
                        live.key("Backspace")
                    } label: { Image(systemName: "delete.left") }
                        .buttonStyle(.screenGlyph)

                    LiveTypingField(focused: $typingFocused, onType: { live.type($0) }, onKey: { live.key($0) },
                                    onPaste: { live.pastePhoneClipboard() })
                        .padding(.horizontal, 12)
                        .frame(height: 36)
                        .background(Theme.Surface.composer, in: Capsule())

                    ScreenMicButton(live: live)

                    Button {
                        Haptics.selection()
                        live.key("Enter")
                    } label: { Image(systemName: "return") }
                        .buttonStyle(.screenGlyph)
                }
                .opacity(dictating ? 0 : 1)
                .allowsHitTesting(!dictating)

                if dictating {
                    DictationPill(dictation: live.dictation) { live.type($0) }
                        .transition(.opacity.combined(with: .scale(scale: 0.96)))
                }
            }
            .animation(Motion.snappy, value: dictating)
            .padding(.horizontal, Theme.Spacing.gutter)
            .padding(.vertical, 8)
        }
        .background(Theme.Surface.background)
        .overlay(alignment: .top) { Divider().overlay(Theme.Surface.separator) }
        .onChange(of: live.dictation.isActive) { _, active in
            if active { typingFocused = false }
        }
    }

    private var dictating: Bool { live.dictation.state != .idle }
}

/// The keyboard's way onto the computer: each character goes over as it
/// is typed, with nothing to send. Only text an input method is still
/// composing (pinyin, kana) stays here, so it is picked on the phone and
/// goes over once chosen. Delete on an empty field is the computer's
/// Backspace, and Return its Enter. A paste (the menu's, or ⌘V on a
/// hardware keyboard) is the phone's clipboard pasted there, whole, not
/// typed out key by key.
struct LiveTypingField: UIViewRepresentable {
    @Binding var focused: Bool
    let onType: (String) -> Void
    let onKey: (String) -> Void
    var onPaste: (() -> Bool)?

    func makeUIView(context: Context) -> Field {
        let field = Field()
        field.placeholder = String(localized: "Type on the computer")
        field.font = .preferredFont(forTextStyle: .subheadline)
        field.adjustsFontForContentSizeCategory = true
        field.autocapitalizationType = .none
        field.autocorrectionType = .no
        field.spellCheckingType = .no
        field.smartQuotesType = .no
        field.smartDashesType = .no
        field.smartInsertDeleteType = .no
        field.returnKeyType = .default
        field.delegate = context.coordinator
        field.addTarget(context.coordinator, action: #selector(Coordinator.changed(_:)), for: .editingChanged)
        field.setContentHuggingPriority(.defaultLow, for: .horizontal)
        field.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        return field
    }

    func updateUIView(_ field: Field, context: Context) {
        context.coordinator.parent = self
        field.onEmptyDelete = { onKey("Backspace") }
        field.onPaste = onPaste
        if focused, !field.isFirstResponder {
            DispatchQueue.main.async { field.becomeFirstResponder() }
        } else if !focused, field.isFirstResponder {
            DispatchQueue.main.async { field.resignFirstResponder() }
        }
    }

    func makeCoordinator() -> Coordinator { Coordinator(parent: self) }

    final class Field: UITextField {
        var onEmptyDelete: (() -> Void)?
        var onPaste: (() -> Bool)?

        override func deleteBackward() {
            if (text ?? "").isEmpty { onEmptyDelete?() } else { super.deleteBackward() }
        }

        override func paste(_ sender: Any?) {
            if onPaste?() != true { super.paste(sender) }
        }
    }

    final class Coordinator: NSObject, UITextFieldDelegate {
        var parent: LiveTypingField

        init(parent: LiveTypingField) { self.parent = parent }

        /// Whatever the field holds once nothing is being composed has
        /// been typed: it goes over, and the field empties again.
        @objc func changed(_ field: UITextField) {
            guard field.markedTextRange == nil, let text = field.text, !text.isEmpty else { return }
            field.text = ""
            parent.onType(text)
        }

        func textFieldShouldReturn(_ field: UITextField) -> Bool {
            changed(field)
            parent.onKey("Enter")
            return false
        }

        func textFieldDidBeginEditing(_ field: UITextField) {
            if !parent.focused { parent.focused = true }
        }

        func textFieldDidEndEditing(_ field: UITextField) {
            if parent.focused { parent.focused = false }
        }
    }
}

// MARK: - Stage

/// The desktop picture at the display's aspect, zoomable, taking touches.
/// With `interactive` off it is only a picture (the floating thumbnail).
struct ScreenStage: View {
    let live: ScreenLiveModel
    @Binding var zoom: PageZoom
    var interactive = true

    private var aspect: CGFloat {
        let size = live.displaySize
        return size.width > 0 && size.height > 0
            ? size.width / size.height
            : (live.frame.map { $0.size.width / max($0.size.height, 1) } ?? 16 / 9)
    }

    var body: some View {
        if interactive {
            // The stage owns the whole room. At 1× the picture sits in the
            // middle of it, letterboxed to the Mac's shape; as it is zoomed
            // the box it shows through grows with it, up to the room, so a
            // phone held upright stops looking at a strip of a magnified
            // desktop and sees as much of it as the screen can hold.
            GeometryReader { room in
                let fit = Self.fit(aspect, in: room.size)
                let viewport = CGSize(width: min(room.size.width, fit.width * zoom.scale),
                                      height: min(room.size.height, fit.height * zoom.scale))
                ZStack(alignment: .topLeading) {
                    layers
                        .frame(width: fit.width * zoom.scale, height: fit.height * zoom.scale)
                        .offset(x: zoom.offset.width, y: zoom.offset.height)
                    PageTouchSurface(size: fit, pageSize: live.displaySize, zoom: $zoom, viewport: viewport, longPress: true) { event in
                        switch event {
                        case .tap(let p):
                            Haptics.impact(.light)
                            live.click(at: p)
                        case .longPress(let p):
                            Haptics.impact(.medium)
                            live.rightClick(at: p)
                        case .scroll(let at, let by):
                            live.scroll(at: at, by: by)
                        }
                    }
                    // The touch view covers the box, not the magnified page:
                    // its origin is the box's, so finger and picture agree.
                    .frame(width: viewport.width, height: viewport.height)
                }
                // Top-leading, never the default centre: the ZStack is as big
                // as the magnified page, and centring it in the box would hide
                // half the overflow above the top with no way to drag it down.
                .frame(width: viewport.width, height: viewport.height, alignment: .topLeading)
                .clipped()
                .background(Color.black)
                .frame(width: room.size.width, height: room.size.height)
                // The room changed shape (the phone turned): a zoom
                // measured in the old one no longer lines up.
                .onChange(of: room.size) { _, _ in
                    if zoom.scale != 1 { zoom = PageZoom() }
                }
            }
            .transaction { $0.animation = nil }
        } else {
            Color.clear
                .aspectRatio(aspect, contentMode: .fit)
                .frame(maxWidth: .infinity)
                .overlay { layers }
                .clipped()
                .background(Color.black)
                .transaction { $0.animation = nil }
        }
    }

    /// The picture at 1×: as wide as the room allows, or as tall.
    static func fit(_ aspect: CGFloat, in room: CGSize) -> CGSize {
        guard room.width > 0, room.height > 0 else { return .zero }
        if room.width / room.height > aspect {
            return CGSize(width: room.height * aspect, height: room.height)
        }
        return CGSize(width: room.width, height: room.width / aspect)
    }

    @ViewBuilder private var layers: some View {
        ZStack {
            if let frame = live.frame, !live.rtcActive {
                Image(uiImage: frame).resizable()
            }
            if let track = live.videoTrack {
                RTCVideoSurface(track: track) { live.videoReady = true }
                    .opacity(live.rtcActive ? 1 : 0)
            }
        }
    }
}

// MARK: - Button style

/// The microphone: tap to start dictating. Lit while listening.
/// The phone's clipboard, pasted on the Mac. Sits first in the key row:
/// the one key the Mac's keyboard cannot offer. Whether there is anything
/// to paste is known without reading the pasteboard (no system notice).
struct ScreenPasteButton: View {
    let live: ScreenLiveModel

    @State private var hasText = UIPasteboard.general.hasStrings

    var body: some View {
        Button {
            Haptics.impact(.light)
            live.pastePhoneClipboard()
        } label: {
            HStack(spacing: 5) {
                Image(systemName: "doc.on.clipboard")
                Text("Paste")
            }
            .font(.footnote.weight(.medium))
            .foregroundStyle(Theme.accent)
            .frame(height: 30)
            .padding(.horizontal, 10)
            .background(Theme.accent.opacity(0.12), in: RoundedRectangle(cornerRadius: 8, style: .continuous))
        }
        .buttonStyle(.pressable)
        .disabled(!live.bound || !hasText)
        .opacity(hasText ? 1 : 0.45)
        .onReceive(NotificationCenter.default.publisher(for: UIPasteboard.changedNotification)) { _ in
            hasText = UIPasteboard.general.hasStrings
        }
        .onReceive(NotificationCenter.default.publisher(for: UIApplication.didBecomeActiveNotification)) { _ in
            hasText = UIPasteboard.general.hasStrings
        }
        .accessibilityLabel("Paste this device's clipboard on the computer")
    }
}

struct ScreenMicButton: View {
    let live: ScreenLiveModel
    /// On the full-screen page's dark chrome.
    var prominent = false

    var body: some View {
        Button {
            Haptics.impact(.light)
            #if DEBUG
            if DevFlags.dictationSample { live.dictation.startSample(); return }
            #endif
            Task { await live.dictation.start() }
        } label: {
            Image(systemName: live.dictation.isActive ? "mic.fill" : "mic")
                .font(prominent ? .footnote.weight(.semibold) : .body.weight(.medium))
                .foregroundStyle(live.dictation.isActive ? Theme.accent : (prominent ? Theme.Text.primary : Theme.Text.primary))
                .frame(width: prominent ? 30 : 36, height: prominent ? 30 : 36)
                .contentShape(Circle())
        }
        .buttonStyle(.plain)
        .opacity(live.bound ? 1 : 0.4)
        .disabled(!live.bound || live.dictation.isActive)
        .accessibilityLabel("Dictate")
    }
}

private struct ScreenGlyphStyle: ButtonStyle {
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

private extension ButtonStyle where Self == ScreenGlyphStyle {
    static var screenGlyph: ScreenGlyphStyle { ScreenGlyphStyle() }
}
