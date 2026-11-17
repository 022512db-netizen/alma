// The Mac's screen filling the phone: the one page that turns with it. A
// desktop is wider than it is tall, so the phone on its side shows it at
// about twice the size the portrait tab can. Black all round, the picture
// in the middle, a thin bar on top (close, status, rotate, mouse mode, mic, keyboard toggle) and
// the keyboard bar below when wanted: on by default upright, off on the
// side, where it would take a third of the height.

import SwiftUI

struct ScreenFullView: View {
    let live: ScreenLiveModel
    let onClose: () -> Void

    @Environment(\.verticalSizeClass) private var vertical
    /// Regular width (an iPad, an open iPhone Duo): the window turns
    /// with the device and has room either way, so no rotate button.
    @Environment(\.horizontalSizeClass) private var horizontal
    @State private var zoom = PageZoom()
    /// nil = the default for the orientation (see `showsKeys`).
    @State private var keysShown: Bool?
    /// Tap the status pill: codec, frame rate and path instead of just the rate.
    @State private var linkDetail = false
    /// The desktop-or-window picker is up.
    @State private var pickingTarget = false
    /// The device is half folded with its hinge across (iPhone Duo on the
    /// table like a laptop).
    @State private var laptopPosture = false
    /// The laptop layout forced on or off by hand; nil follows the posture.
    /// A change of posture hands the choice back.
    @State private var laptopChoice: Bool? = DevFlags.screenLaptop ? true : nil
    /// Mouse mode as it was before the laptop layout turned it on.
    @State private var mouseBeforeLaptop: Bool?
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private var landscape: Bool { vertical == .compact }
    /// The laptop layout: the screen above the hinge, keys and trackpad below.
    private var laptop: Bool { laptopChoice ?? laptopPosture }
    private var showsKeys: Bool { keysShown ?? !landscape }

    var body: some View {
        ZStack {
            Color.black.ignoresSafeArea()
            if laptop {
                ScreenLaptopLayout(live: live) { content }
                    .transition(reduceMotion ? .opacity : .asymmetric(insertion: .opacity.combined(with: .offset(y: 16)),
                                                                      removal: .opacity))
            } else {
                content
            }
        }
        .animation(.timingCurve(0.23, 1, 0.32, 1, duration: 0.28), value: laptop)
        .onScreenLaptopPosture { now in
            laptopPosture = now
            laptopChoice = DevFlags.screenLaptop ? true : nil
        }
        .onChange(of: laptop, initial: true) { old, on in enterLaptop(on, changed: old != on) }
        .overlay(alignment: .bottom) {
            if live.locked, live.connected {
                ScreenUnlockCard(live: live)
                    .transition(.opacity.combined(with: .move(edge: .bottom)))
            } else if live.mouseHintShown, live.hasPicture, !laptop {
                ScreenMouseHint(live: live)
                    .transition(.opacity.combined(with: .move(edge: .bottom)))
            }
        }
        .animation(Motion.snappy, value: live.locked)
        .animation(Motion.snappy, value: live.mouseHintShown)
        .safeAreaInset(edge: .top, spacing: 0) { topBar }
        .safeAreaInset(edge: .bottom, spacing: 0) {
            if laptop {
                EmptyView()
            } else if live.bound, showsKeys {
                ScreenKeyboardBar(live: live)
            } else if live.bound, live.dictation.state != .idle {
                // Keys hidden (landscape): the words float over the picture.
                DictationPill(dictation: live.dictation, onSend: { live.type($0) }, prominent: true)
                    .floatingChrome(Capsule())
                    .padding(.horizontal, Theme.Spacing.gutter)
                    .padding(.bottom, 8)
                    .transition(.opacity.combined(with: .move(edge: .bottom)))
            }
        }
        .animation(Motion.snappy, value: live.dictation.state != .idle)
        .sheet(isPresented: $pickingTarget) {
            ScreenTargetPicker(live: live)
        }
        .statusBarHidden(landscape || laptop)
        .preferredColorScheme(.dark)
        .onAppear {
            live.retain()
            OrientationLock.allow(OrientationLock.base)
            #if DEBUG
            if DevFlags.screenLandscape {
                Task { @MainActor in
                    try? await Task.sleep(for: .milliseconds(1200))
                    OrientationLock.request(.landscapeRight)
                }
            }
            if DevFlags.dictationSample {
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
        .onDisappear {
            live.release()
            // Fallback for a dismissal that did not come through close().
            OrientationLock.allow(OrientationLock.base)
        }
    }

    /// The rotate button, for a phone with its rotation lock on (it never
    /// turns by itself then). Sideways pins landscape until it is pressed
    /// again; upright hands the choice back to the phone, so one held on its
    /// side with the lock off simply turns back.
    private func turn() {
        Haptics.selection()
        if OrientationLock.isSideways {
            OrientationLock.allow(OrientationLock.base)
            OrientationLock.request(.portrait)
        } else {
            OrientationLock.allow(.landscape)
            OrientationLock.request(.landscapeRight)
        }
    }

    /// The laptop's trackpad drives the pointer, so mouse mode comes on with
    /// it, and goes back to what it was after. A zoom measured in the other
    /// layout's room no longer lines up.
    private func enterLaptop(_ on: Bool, changed: Bool) {
        if changed { zoom = PageZoom() }
        if on {
            guard mouseBeforeLaptop == nil else { return }
            mouseBeforeLaptop = live.mouseMode
            live.mouseMode = true
            live.dismissMouseHint()
        } else if let before = mouseBeforeLaptop {
            mouseBeforeLaptop = nil
            live.mouseMode = before
        }
    }

    /// Hand the orientation back before the cover goes. Pinned sideways by
    /// the rotate button, the phone may well be upright under its rotation
    /// lock: the chat beneath turns upright during the dismissal rather than
    /// staying on its side. Otherwise it simply follows the phone.
    private func close() {
        Haptics.selection()
        let pinned = OrientationLock.mask == .landscape
        OrientationLock.allow(OrientationLock.base)
        if pinned { OrientationLock.request(.portrait) }
        onClose()
    }

    // MARK: - Top bar

    private var topBar: some View {
        HStack(spacing: 8) {
            Button(action: close) {
                Image(systemName: "xmark")
                    .font(.footnote.weight(.semibold))
                    .frame(width: 30, height: 30)
                    .contentShape(Circle())
            }
            .buttonStyle(.plain)
            .foregroundStyle(Theme.Text.primary)
            .floatingChrome(Circle())
            .accessibilityLabel("Close")

            Spacer(minLength: 0)

            HStack(spacing: 6) {
                Circle()
                    .fill(live.bound ? Theme.accent : Theme.Text.tertiary)
                    .frame(width: 6, height: 6)
                // Whole or not at all: upright, the bar's buttons leave it
                // a few letters, and "15…" says nothing the dot doesn't.
                ViewThatFits(in: .horizontal) {
                    Text(statusText)
                        .font(.footnote)
                        .foregroundStyle(Theme.Text.secondary)
                        .lineLimit(1)
                        .contentTransition(.opacity)
                        .animation(Motion.snappy, value: live.clipboardNotice)
                        .animation(Motion.snappy, value: live.windowClosedNotice)
                        .contentShape(Rectangle())
                        .onTapGesture {
                            guard live.link != nil else { return }
                            Haptics.selection()
                            withAnimation(Motion.snappy) { linkDetail.toggle() }
                        }
                        .accessibilityAddTraits(live.link != nil ? .isButton : [])
                    Color.clear.frame(width: 0, height: 0)
                        .accessibilityLabel(statusText)
                }
                if zoom.scale > 1 {
                    Button {
                        Haptics.selection()
                        withAnimation(Motion.snappy) { zoom = PageZoom() }
                    } label: { Text("1×").font(.footnote.weight(.medium)) }
                        .buttonStyle(.plain)
                        .foregroundStyle(Theme.Text.primary)
                }
            }
            .padding(.horizontal, 12)
            .frame(height: 30)
            .floatingChrome(Capsule(), interactive: false)

            Spacer(minLength: 0)

            if live.windowsSupported {
                ScreenTargetButton(live: live, floating: true) { pickingTarget = true }
                    .layoutPriority(1)
            } else if live.displays.count > 1 {
                ScreenDisplayMenu(live: live, side: 30)
                    .floatingChrome(Circle())
            }

            if horizontal != .regular, !laptop {
                Button(action: turn) {
                    Image(systemName: landscape ? "rectangle.portrait.rotate" : "rectangle.landscape.rotate")
                        .font(.footnote.weight(.semibold))
                        .frame(width: 30, height: 30)
                        .contentShape(Circle())
            }
            .buttonStyle(.plain)
            .foregroundStyle(Theme.Text.primary)
            .floatingChrome(Circle())
            .accessibilityLabel(landscape ? "Turn upright" : "Turn sideways")
            }

            if live.bound {
                ScreenMouseModeButton(live: live, floating: true)
            }

            ScreenMicButton(live: live, prominent: true)
                .floatingChrome(Circle())

            Button {
                Haptics.selection()
                if laptop {
                    laptopChoice = false
                } else {
                    withAnimation(Motion.snappy) { keysShown = !showsKeys }
                }
            } label: {
                Image(systemName: showsKeys || laptop ? "keyboard.chevron.compact.down" : "keyboard")
                    .font(.footnote.weight(.semibold))
                    .frame(width: 30, height: 30)
                    .contentShape(Circle())
            }
            .buttonStyle(.plain)
            .foregroundStyle(Theme.Text.primary)
            .floatingChrome(Circle())
            .disabled(!live.bound && !laptop)
            .accessibilityLabel(showsKeys || laptop ? "Hide keys" : "Show keys")
            // Long press: the laptop layout by hand (an iPad, a Duo held flat).
            .contextMenu {
                Toggle(isOn: Binding(get: { laptop }, set: { laptopChoice = $0 })) {
                    Label("Laptop layout", systemImage: "laptopcomputer")
                }
            }
        }
        .padding(.horizontal, Theme.Spacing.gutter)
        .padding(.vertical, 6)
    }

    private var statusText: String {
        if !live.connected { return live.lastError ?? String(localized: "Connecting…") }
        guard live.bound else { return live.lastError ?? String(localized: "No display") }
        if live.windowClosedNotice { return String(localized: "The window was closed") }
        if live.clipboardNotice { return String(localized: "Copied from the computer") }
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
            ScreenStage(live: live, zoom: $zoom)
                .background { HardwareKeyCatcher(live: live).frame(width: 1, height: 1) }
                .onAppear {
                    guard DevFlags.browserZoom > 1, zoom.scale == 1 else { return }
                    zoom = PageZoom(scale: CGFloat(DevFlags.browserZoom), offset: .zero)
                }
        } else {
            ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }
}
