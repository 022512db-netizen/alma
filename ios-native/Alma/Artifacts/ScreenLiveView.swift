// The Screen tab of the workspace sheet: the Mac's desktop, live, with
// the phone driving it. A thin status line on top, the picture in the
// middle (tap clicks, hold and lift right-clicks, drag scrolls, pinch zooms the
// view locally; in mouse mode the fingers drive a pointer instead, as on a
// trackpad: ScreenPointer.swift), and a keyboard bar at the bottom: a row of keys the
// software keyboard lacks, then the phone's keyboard, typing straight into
// whatever has focus on the computer. There is no input box: the keyboard
// comes up by itself when a click lands in a text field on the Mac (and
// goes away when the focus leaves), as remote-desktop apps do it.

import SwiftUI
import UIKit
import WebRTC

struct ScreenLiveView: View {
    let live: ScreenLiveModel

    @State private var zoom = PageZoom()
    /// Dev only (ALMA_DEV_SCREEN_REMOUNT): bumped to put up a fresh full
    /// page, as jym's phone did around each Control tap.
    @State private var devRemount = 0
    /// Tap the status line: codec, frame rate and path instead of just the rate.
    @State private var linkDetail = false
    /// The stage's room (global, its sides' safe area left out), to tell
    /// the full page where the picture is.
    @State private var stageRoom: CGRect = .zero
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    /// The Computer page fills the screen and draws the full page itself
    /// (ComputerSheet): no cover presented from here.
    @Environment(\.screenFullInPlace) private var fullInPlace

    /// The same screen filling the phone, free to turn with it (the
    /// model's, so a rebuild of this page never takes it away).
    private var fullScreen: Bool { live.fullPage.shown }
    private var fullByFold: Bool { live.fullPage.byFold }
    private var stageHidden: Bool { live.fullPage.stageHidden }
    /// The system cover, where the full page is not drawn in place.
    private var coverShown: Binding<Bool> {
        Binding(get: { !fullInPlace && live.fullPage.shown },
                set: { if !fullInPlace, !$0 { live.fullPage.close() } })
    }

    var body: some View {
        VStack(spacing: 0) {
            statusLine
            Divider().overlay(Theme.Surface.separator)
            ZStack {
                Theme.Surface.grouped.ignoresSafeArea()
                content
            }
            .overlay(alignment: .bottom) {
                if live.locked, live.connected {
                    ScreenUnlockCard(live: live)
                        .transition(.opacity.combined(with: .move(edge: .bottom)))
                } else if live.unlockAtComputer, live.connected, live.hasPicture {
                    ScreenUnlockAtComputerCard(hint: live.unlockHint)
                        .transition(.opacity.combined(with: .move(edge: .bottom)))
                } else if live.mouseHintShown, live.hasPicture {
                    ScreenMouseHint(live: live)
                        .transition(.opacity.combined(with: .move(edge: .bottom)))
                }
            }
            .animation(Motion.snappy, value: live.locked)
            .animation(Motion.snappy, value: live.unlockAtComputer)
            .animation(Motion.snappy, value: live.mouseHintShown)
            .onChange(of: live.hasPicture, initial: true) { _, has in if has { live.offerHint() } }
        }
        .safeAreaInset(edge: .bottom, spacing: 0) {
            if live.bound { ScreenKeyboardBar(live: live) }
        }
        // The Control picker, drawn here over the page (see ScreenTargetPanel).
        .overlay { ScreenTargetPanel(live: live, host: .page) }
        // The full page gone by any way (its close, the fold undone): a
        // picker left up on it must not come back with the next one.
        .onChange(of: fullScreen) { _, on in
            if !on, live.targetPickerOn == .fullScreen { live.closeTargetPicker() }
        }
        // Where the full page is not drawn in place (a sheet on a phone, a
        // workspace's tab), the system cover; ScreenFullPageCover is the
        // page, the same either way.
        //
        // Its black is its own, the presentation's clear: a full-screen
        // presentation with a background of its own takes every page under
        // it off the screen once it is up, and an iPhone Duo's pages off the
        // screen read another width and lay out again — the family of
        // pages that went the moment they were up. Over a clear one they
        // stay where they are.
        .fullScreenCover(isPresented: coverShown) {
            ScreenFullPageCover(live: live)
                .background {
                    if !live.fullPage.byFold { Color.black.ignoresSafeArea() }
                }
                .presentationBackground(.clear)
                .id(devRemount)
        }
        #if DEBUG
        // jym's log: the full page went and came back 18 ms after each
        // Control tap. Do the same here, so a test sees Control survive it.
        .onChange(of: live.targetPickerOn) {
            guard ProcessInfo.processInfo.environment["ALMA_DEV_SCREEN_REMOUNT"] == "1" else { return }
            Task { @MainActor in
                try? await Task.sleep(for: .milliseconds(15))
                devRemount += 1
            }
        }
        #endif
        // A Duo folded like a laptop becomes one from here too, not only
        // from the full page: the picture goes up out of this one into the
        // lid (see ScreenFullView), no cover sliding up over it. Unfolded,
        // the page stays, the whole screen.
        .onScreenLaptopPosture { now in
            live.fullPage.hostFolded = now
            let next = ScreenLaptopPosture.fullPage(
                folded: now || DevFlags.screenLaptop, shown: fullScreen, byFold: fullByFold)
            if next.shown, !fullScreen {
                Log.view.info("hinge: folded, the full page opens")
                openByFold(hand: nil)
            } else if next.shown != fullScreen || next.byFold != fullByFold {
                Log.view.info("hinge: folded \(now), the full page \(next.shown ? "stays" : "goes")")
                if next.shown { live.fullPage.byFold = next.byFold } else { live.fullPage.close() }
            }
        } hand: { p in
            // The hand has started folding: the page comes up at once, so
            // the picture can go with the hand from the first degree, but
            // only once until the phone has been flat again (HandGate).
            guard !fullScreen else { live.handGate.whileShown(p); return }
            guard !reduceMotion, live.hasPicture, live.handGate.opens(p) else { return }
            Log.view.info("hinge: the hand opens the full page at p=\(String(format: "%.3f", p))")
            openByFold(hand: p)
        }
        .onAppear {
            live.retain()
            #if DEBUG
            if DevFlags.screenWindows != "" {
                // "desktop": the stand-in Mac's whole desktop, its windows
                // listed (the window orb's).
                let mode = DevFlags.screenWindows
                live.debugSeedWindows(targeting: mode == "window" || mode == "closed" || mode == "settings")
                if mode == "desktop", DevFlags.screenFull { live.fullPage.shown = true }
                Task { @MainActor in
                    try? await Task.sleep(for: .milliseconds(900))
                    if mode == "closed" {
                        live.debugReceive(["type": "status", "bound": true, "width": 1512, "height": 982,
                                           "windows": true, "windowClosed": true])
                    } else if mode != "window" && mode != "desktop" {
                        live.openTargetPicker(on: .page)
                    }
                }
            } else if DevFlags.screenMouse != "", !live.bound {
                // The stand-in Mac, on the whole desktop.
                live.debugSeedWindows(targeting: false)
                if DevFlags.screenFull { live.fullPage.shown = true }
            }
            if ProcessInfo.processInfo.environment["ALMA_DEV_SCREEN_KEYBOARD"] == "1" {
                // The phone's keyboard up over the picture, as a click into a field on the Mac raises it.
                Task { @MainActor in
                    try? await Task.sleep(for: .milliseconds(1500))
                    live.keyboardShown = true
                }
            }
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
                .foregroundStyle(live.clipboardNotice || live.windowClosedNotice ? Theme.Text.primary : Theme.Text.secondary)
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
            Spacer(minLength: 0)
            if live.windowsSupported {
                // Its name before the status words: those can give way.
                ScreenTargetButton(live: live) { live.openTargetPicker(on: .page) }
                    .layoutPriority(1)
            } else if live.displays.count > 1 {
                ScreenDisplayMenu(live: live)
            }
            if live.bound, live.workspaces.count > 1 {
                ScreenWorkspaceMenu(live: live)
            }
            if live.rtcActive {
                ScreenQualityMenu(live: live)
            }
            if live.bound {
                ScreenMouseModeButton(live: live)
            }
            if live.audioTrack != nil {
                Button {
                    Haptics.selection()
                    live.soundMuted.toggle()
                } label: {
                    Image(systemName: live.soundMuted ? "speaker.slash.fill" : "speaker.wave.2.fill")
                        .font(.footnote.weight(.medium))
                        .foregroundStyle(Theme.Text.primary)
                        .frame(width: 28, height: 28)
                        .contentShape(Rectangle())
                        .contentTransition(.symbolEffect(.replace))
                }
                .buttonStyle(.plain)
                .accessibilityLabel(live.soundMuted ? "Unmute" : "Mute")
            }
            if live.bound, !live.locked, !live.unlockAtComputer {
                ScreenLockButton(live: live)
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
                .accessibilityIdentifier("screen.zoomReset")
            }
            if live.hasPicture {
                Button {
                    Haptics.selection()
                    withAnimation(ScreenFullPageCover.rise) { live.fullPage.shown = true }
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
        if !live.connected { return live.lastError ?? String(localized: "Connecting…") }
        guard live.bound else { return live.lastError ?? String(localized: "No display") }
        if live.unlockAtComputer { return live.unlockStatus }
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
        } else if live.connected, live.unlockAtComputer, !live.hasPicture {
            // Windows' lock screen: say so and wait, no Try Again to spin on.
            ContentUnavailableView {
                Label("The computer is locked", systemImage: "lock.fill")
            } description: { Text(live.unlockHint) }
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
        ScreenStage(live: live, zoom: $zoom, clearOfSides: true, tellsCanvas: !fullScreen)
            .opacity(stageHidden ? 0 : 1)
            // Edge to edge: a side the status bar or the camera keeps
            // (an opened-out Duo held sideways, a phone's notch) is
            // trackpad too, and the picture sits in the middle of the
            // screen, not of what the bars leave.
            .ignoresSafeArea(.container, edges: .horizontal)
            .onGeometryChange(for: CGRect.self) { g in
                let side = ScreenStage.side(g.safeAreaInsets)
                return g.frame(in: .global).insetBy(dx: side, dy: 0)
            } action: { stageRoom = $0; noteDock() }
            .onChange(of: zoom.scale) { noteDock() }
            .background {
                // Not under a full page drawn over it: that page's own
                // catcher takes the keys, and this one, put back when the
                // page goes, takes them again.
                if !(fullInPlace && fullScreen) { HardwareKeyCatcher(live: live).frame(width: 1, height: 1) }
            }
            .onAppear { seedZoom() }
            #if DEBUG
            .background(StageWindowProbe(live: live).allowsHitTesting(false))
            #endif
    }

    /// The fold opens the full page: no motion of its own, the picture
    /// starting where this one is.
    private func openByFold(hand: Double?) {
        live.handGate.pageOpened()
        noteDock()
        var t = Transaction()
        t.disablesAnimations = true
        withTransaction(t) {
            live.fullPage.handStart = hand
            live.fullPage.byFold = true
            live.fullPage.shown = true
        }
        hideStageUnderPage()
    }

    /// A moment after the page opened by the fold is up: its own picture
    /// has drawn by then, so hiding this one never leaves a gap.
    private func hideStageUnderPage() {
        Task { @MainActor in
            try? await Task.sleep(for: .milliseconds(60))
            if fullScreen, fullByFold { live.fullPage.stageHidden = true }
        }
    }

    /// Where this picture is, for the full page's fold to start from.
    private func noteDock() {
        let dock = ScreenStage.pictureRect(ScreenStage.aspect(of: live), in: stageRoom, scale: zoom.scale)
        if live.fullPage.dock != dock { live.fullPage.dock = dock }
    }

    private func seedZoom() {
        guard DevFlags.browserZoom > 1, zoom.scale == 1 else { return }
        zoom = PageZoom(scale: CGFloat(DevFlags.browserZoom), offset: .zero)
    }
}

// MARK: - Lock screen

/// Shown while the Mac sits behind its lock screen: its login password
/// unlocks it from here, as remote-desktop apps do. Remembered (in this
/// phone's Keychain) it is typed for you the next time the phone finds
/// the computer locked.
struct ScreenUnlockCard: View {
    let live: ScreenLiveModel

    @State private var password = ""
    @State private var remember = true
    @FocusState private var focused: Bool

    private var unlocking: Bool { live.unlockState == .unlocking }

    private var failure: String? {
        if case .failed(let message) = live.unlockState { return message }
        return nil
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(alignment: .top, spacing: 10) {
                Image(systemName: "lock.fill")
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(Theme.accent)
                    .frame(width: 20, height: 20)
                VStack(alignment: .leading, spacing: 2) {
                    Text("The computer is locked")
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(Theme.Text.primary)
                    Text(failure ?? (unlocking ? String(localized: "Unlocking…") : String(localized: "Enter its login password to unlock it.")))
                        .font(.footnote)
                        .foregroundStyle(failure != nil ? Theme.Text.destructive : Theme.Text.secondary)
                        .contentTransition(.opacity)
                        .fixedSize(horizontal: false, vertical: true)
                }
                Spacer(minLength: 0)
            }
            HStack(spacing: 8) {
                SecureField("Login password", text: $password)
                    .textContentType(nil)
                    .autocorrectionDisabled()
                    .textInputAutocapitalization(.never)
                    .submitLabel(.go)
                    .onSubmit(submit)
                    .focused($focused)
                    .disabled(unlocking)
                    .padding(.horizontal, 12)
                    .frame(height: 40)
                    .background(Theme.Surface.composer, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                Button(action: submit) {
                    ZStack {
                        if unlocking {
                            ProgressView().tint(Theme.Palette.primaryForeground)
                        } else {
                            Image(systemName: "arrow.right")
                                .font(.subheadline.weight(.semibold))
                        }
                    }
                    .foregroundStyle(Theme.Palette.primaryForeground)
                    .frame(width: 40, height: 40)
                    .background(Theme.accent, in: Circle())
                    .opacity(password.isEmpty && !unlocking ? 0.45 : 1)
                }
                .buttonStyle(.pressable)
                .disabled(password.isEmpty || unlocking)
                .accessibilityLabel("Unlock")
            }
            Toggle(isOn: $remember) {
                Text("Remember on this iPhone")
                    .font(.footnote)
                    .foregroundStyle(Theme.Text.secondary)
            }
            .tint(Theme.accent)
        }
        .padding(16)
        .floatingChrome(RoundedRectangle(cornerRadius: 18, style: .continuous), interactive: false)
        .frame(maxWidth: 440)
        .padding(.horizontal, Theme.Spacing.gutter)
        .padding(.bottom, 12)
        .animation(Motion.snappy, value: live.unlockState)
        .onChange(of: live.unlockState) { _, state in
            if case .failed = state { password = "" }
        }
    }

    private func submit() {
        guard !password.isEmpty, !unlocking else { return }
        Haptics.impact(.light)
        focused = false
        live.unlock(password: password, remember: remember)
    }
}

/// Windows behind its lock screen, over the last picture: no app can see or
/// type into it, so the card says where to unlock it instead of taking a
/// password, and goes away by itself when the picture comes back. Linux's
/// lock screen takes keys, so there it says to type the password instead.
struct ScreenUnlockAtComputerCard: View {
    var hint: String = ScreenLiveModel.unlockAtComputerText
    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            Image(systemName: "lock.fill")
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(Theme.accent)
                .frame(width: 20, height: 20)
            VStack(alignment: .leading, spacing: 2) {
                Text("The computer is locked")
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(Theme.Text.primary)
                Text(hint)
                    .font(.footnote)
                    .foregroundStyle(Theme.Text.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            Spacer(minLength: 0)
        }
        .padding(16)
        .floatingChrome(RoundedRectangle(cornerRadius: 18, style: .continuous), interactive: false)
        .frame(maxWidth: 440)
        .padding(.horizontal, Theme.Spacing.gutter)
        .padding(.bottom, 12)
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("screen.unlockAtComputer")
    }
}

/// Lock the computer from the phone (as ⌃⌘Q does at the desk).
struct ScreenLockButton: View {
    let live: ScreenLiveModel

    var body: some View {
        Button {
            Haptics.impact(.medium)
            live.lockComputer()
        } label: {
            Image(systemName: "lock")
                .font(.footnote.weight(.medium))
                .foregroundStyle(Theme.Text.primary)
                .frame(width: 28, height: 28)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel("Lock computer")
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

// MARK: - Workspaces

/// The shown monitor's workspaces (Hyprland, Sway), like the bar on that
/// desk: the label is the one on screen, the menu switches to another.
struct ScreenWorkspaceMenu: View {
    let live: ScreenLiveModel
    var side: CGFloat = 28
    var floating = false

    var body: some View {
        let current = live.workspaces.first(where: \.active)
        Menu {
            Picker("Workspace", selection: Binding(
                get: { current?.id ?? "" },
                set: { id in
                    guard id != current?.id else { return }
                    Haptics.selection()
                    live.show(workspace: id)
                }
            )) {
                ForEach(live.workspaces) { w in
                    VStack {
                        Text(verbatim: w.name)
                        if !w.apps.isEmpty { Text(verbatim: w.apps.joined(separator: ", ")) }
                    }
                    .tag(w.id)
                }
            }
            .pickerStyle(.inline)
        } label: {
            Text(verbatim: current?.name ?? "–")
                .font(.footnote.weight(.semibold).monospacedDigit())
                .lineLimit(1)
                .foregroundStyle(Theme.Text.primary)
                .padding(.horizontal, 6)
                .frame(minWidth: side, minHeight: side)
                .background {
                    RoundedRectangle(cornerRadius: 6, style: .continuous)
                        .strokeBorder(Theme.Text.secondary.opacity(floating ? 0 : 0.5), lineWidth: 1)
                        .padding(4)
                }
                .contentShape(Rectangle())
                .contentTransition(.numericText())
                .animation(Motion.snappy, value: current?.id)
        }
        .accessibilityLabel("Workspace")
        .accessibilityValue(Text(verbatim: current?.name ?? ""))
    }
}

// MARK: - Keyboard bar

/// The computer's desktop in a sheet of its own: from the button beside
/// Settings on the chats list, and from an agent pane's menu.
/// A tab of the computer's Chrome, live (`/ws/chrome?tab=`): the page
/// that a link from an agent's chat opened there, with the sign-ins only
/// that computer has.
private struct RemoteBrowserPage: View {
    @AppEnvironment private var app
    let tab: Int
    @State private var live: BrowserLiveModel?

    var body: some View {
        Group {
            if let live {
                BrowserLiveView(live: live, path: "/ws/chrome?ack=1&tab=\(tab)", chrome: true)
            } else {
                Theme.Surface.grouped
            }
        }
        .onAppear { if live == nil { live = BrowserLiveModel(app: app) } }
    }
}

/// The full-screen page, as the Computer page opens it: by the button, or
/// by folding the phone. Drawn by ComputerSheet over the page where the
/// page fills the screen, else presented by ScreenLiveView as a cover.
struct ScreenFullPageCover: View {
    let live: ScreenLiveModel

    /// Coming up, as a cover does (strong ease-out); going, quicker.
    static let rise = Animation.timingCurve(0.23, 1, 0.32, 1, duration: 0.32)
    static let sink = Animation.timingCurve(0.23, 1, 0.32, 1, duration: 0.24)

    var body: some View {
        let f = live.fullPage
        ScreenFullView(live: live, hostFolded: f.hostFolded, openedByFold: f.byFold,
                       dock: f.dock, handStart: f.handStart) {
            withAnimation(Self.sink) { live.fullPage.close() }
        } onDocked: {
            // Flat again before the fold got anywhere: the picture is
            // back on the page, and this one goes with no motion. The hand
            // can't bring it up again till the phone has been flat.
            Log.view.info("hinge: back where it lay, the full page goes (the hand waits for flat)")
            var t = Transaction()
            t.disablesAnimations = true
            withTransaction(t) { live.fullPage.close() }
        }
        .background(FullPageHostProbe(live: live).allowsHitTesting(false))
        #if DEBUG
        .overlay(alignment: .bottomTrailing) {
            // For UI tests: whether the Computer page under it is still on
            // the screen.
            Text(verbatim: live.debugStageOnWindow ? "under on" : "under off")
                .font(.system(size: 4)).opacity(0.01).allowsHitTesting(false)
                .accessibilityIdentifier("screen.underOnWindow")
        }
        #endif
    }
}

/// Tells the model when the controller the full page is up in goes off
/// the screen with the page still open (ScreenLiveModel.fullPageTakenDown):
/// the presented one it sits in, or, drawn in place, the page's own. Its
/// content built again in the same controller (a remount) leaves that
/// controller on the screen, and is not counted.
private struct FullPageHostProbe: UIViewRepresentable {
    let live: ScreenLiveModel

    func makeUIView(context: Context) -> Probe {
        let view = Probe()
        view.isUserInteractionEnabled = false
        view.live = live
        return view
    }

    func updateUIView(_ view: Probe, context: Context) { view.live = live }

    final class Probe: UIView {
        weak var live: ScreenLiveModel?
        private weak var host: UIViewController?

        override func didMoveToWindow() {
            super.didMoveToWindow()
            guard window != nil else { return }
            var found: UIViewController?
            var next: UIResponder? = self.next
            while let r = next {
                if let vc = r as? UIViewController {
                    found = vc
                    if let presenting = vc.presentingViewController, presenting.presentedViewController === vc { break }
                }
                next = r.next
            }
            host = found
            #if DEBUG
            dropBySystem()
            #endif
        }

        override func willMove(toWindow newWindow: UIWindow?) {
            super.willMove(toWindow: newWindow)
            guard newWindow == nil, let host else { return }
            let dismissed = host.isBeingDismissed
            DispatchQueue.main.async { [weak live] in
                guard dismissed || host.viewIfLoaded?.window == nil else { return }
                live?.fullPageTakenDown()
            }
        }

        #if DEBUG
        /// ALMA_DEV_SCREEN_SYSTEM_DROP=1: 2.5s after the page is up, the
        /// presentation under it lets it go (a UIKit dismissal, `shown`
        /// left as it is), as whatever looped on the Duo's outer display did.
        private func dropBySystem() {
            guard ProcessInfo.processInfo.environment["ALMA_DEV_SCREEN_SYSTEM_DROP"] == "1" else { return }
            Task { @MainActor [weak self] in
                try? await Task.sleep(for: .milliseconds(2500))
                guard let self, window != nil, live?.fullPage.shown == true, let host,
                      let presenting = host.presentingViewController, presenting.presentedViewController === host else { return }
                Log.view.info("dev: the system takes the full page down")
                presenting.dismiss(animated: true)
            }
        }
        #endif
    }
}

#if DEBUG
/// For UI tests: whether the Computer page's stage is still on the screen
/// (in a window) while the full page is up over it.
private struct StageWindowProbe: UIViewRepresentable {
    let live: ScreenLiveModel

    func makeUIView(context: Context) -> Probe {
        let view = Probe()
        view.live = live
        return view
    }

    func updateUIView(_ view: Probe, context: Context) { view.live = live }

    final class Probe: UIView {
        weak var live: ScreenLiveModel?
        override func didMoveToWindow() {
            super.didMoveToWindow()
            let on = window != nil
            DispatchQueue.main.async { [weak live] in live?.debugStageOnWindow = on }
        }
    }
}
#endif

/// The Computer page fills the screen and draws the full page over itself.
extension EnvironmentValues {
    @Entry var screenFullInPlace = false
}

struct ComputerSheet: View {
    let live: ScreenLiveModel
    /// The link this sheet came up to show in the computer's browser, if any.
    var link: URL? = nil
    let done: () -> Void
    /// Presented as a cover (PageSheet, regular width): it is the whole
    /// screen, so the full page is drawn here, in the page's own tree.
    /// Presented as a cover of its own at the end of the chain (the chats
    /// list's or the agent pane's cover, then this one), it was taken down
    /// the moment it was up on an opened-out iPhone Duo, every time.
    @Environment(\.pageSheetFillsScreen) private var fillsScreen

    private var fullInPlace: Bool { fillsScreen && live.fullPage.shown }
    /// Dev only (ALMA_DEV_SCREEN_DROP_LOOP): bumped to build the page again
    /// while the full page is up, taking down the cover it presented.
    @State private var devPresenter = 0

    var body: some View {
        page
            .id(devPresenter)
            #if DEBUG
            // The page under the full page built again and again while it
            // is up, as whatever looped on the Duo's outer display did: each
            // rebuild takes the cover down, and `shown` puts it back up.
            .task(id: live.fullPage.shown) {
                guard live.fullPage.shown, ProcessInfo.processInfo.environment["ALMA_DEV_SCREEN_DROP_LOOP"] == "1" else { return }
                while !Task.isCancelled, live.fullPage.shown {
                    try? await Task.sleep(for: .milliseconds(900))
                    guard !Task.isCancelled, live.fullPage.shown else { return }
                    devPresenter += 1
                }
            }
            #endif
            .accessibilityHidden(fullInPlace)
            .environment(\.screenFullInPlace, fillsScreen)
            .overlay {
                if fullInPlace {
                    ScreenFullPageCover(live: live)
                        .background {
                            // A page the fold opened brings its own black in
                            // over the picture; the button's comes up dark.
                            (live.fullPage.byFold ? Color.clear : Color.black)
                                .contentShape(Rectangle())
                                .ignoresSafeArea()
                        }
                        #if DEBUG
                        .overlay(alignment: .bottomLeading) {
                            // For UI tests: the full page is drawn here, not presented.
                            Text(verbatim: "in place").opacity(0.01).allowsHitTesting(false)
                                .accessibilityIdentifier("screen.fullInPlace")
                        }
                        #endif
                        .environment(\.screenFullInPlace, true)
                        .transition(.move(edge: .bottom))
                }
            }
    }

    private var page: some View {
        NavigationStack {
            Group {
                if let tab = live.chromeTab {
                    RemoteBrowserPage(tab: tab)
                } else {
                    ScreenLiveView(live: live)
                }
            }
                .overlay {
                    if let opening = live.openingLink {
                        VStack(spacing: 10) {
                            ProgressView()
                            Text("Opening \(opening.host() ?? opening.absoluteString) on the computer…")
                                .font(.subheadline)
                                .foregroundStyle(Theme.Text.secondary)
                                .multilineTextAlignment(.center)
                        }
                        .padding(20)
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                        .background(Theme.Surface.background)
                        .transition(.opacity)
                    }
                }
                .animation(.timingCurve(0.23, 1, 0.32, 1, duration: 0.2), value: live.openingLink)
                .navigationTitle(link?.host() ?? String(localized: "Computer"))
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    if let link {
                        // The way back to this phone for a link that needs nothing of the computer's.
                        ToolbarItem(placement: .cancellationAction) {
                            Button("Open on This Device", systemImage: "safari") {
                                UIApplication.shared.open(link)
                                done()
                            }
                        }
                    }
                    ToolbarItem(placement: .confirmationAction) {
                        Button("Done", action: done)
                    }
                }
        }
        .presentationDragIndicator(.visible)
    }
}

/// A row of keys the software keyboard lacks, then the keyboard button:
/// the phone's keyboard types straight into whatever has focus on the
/// computer, with no box to type into first. ⌘ ⌃ ⌥ ⇧ stay held for the
/// next key (twice: locked), and ⋯ opens the function keys and shortcuts.
/// Shared by the Screen tab and the full-screen page.
struct ScreenKeyboardBar: View {
    let live: ScreenLiveModel
    /// Over the picture (the full-screen page): a dark glass panel, the
    /// keyboard's own look, so it reads as one with the keyboard under it.
    var floating = false
    /// Puts the bar away, keyboard and all (the full-screen page: back to
    /// its corner button). Nil: the bar has no way out of its own.
    var onHide: (() -> Void)? = nil

    @Environment(\.screenKeyFill) private var fillOverride
    /// Every key on the bar, modifiers and Paste included, wears this one
    /// fill. The bar's own keys once took the composer's (opaque) while the
    /// modifiers took the see-through one from the environment: over a
    /// light desktop half the row was grey and half black (photo, a Duo,
    /// 2026-12-02 19:25).
    private var keyFill: Color { floating ? Self.floatingFill : fillOverride ?? Theme.Surface.composer }
    /// The keys' fill on the floating panel: the system keyboard's keys
    /// on its dark glass.
    static let floatingFill = Color.white.opacity(0.14)
    /// The floating panel's tint: dark enough that the desktop under it
    /// never shows through as a light patch beside a dark one.
    static let floatingTint = Color.black.opacity(0.55)

    @State private var moreShown = false
    /// What the phone's input method is still composing (pinyin, kana):
    /// shown in the button, since the field it lives in is not.
    @State private var composing = ""
    /// This bar's claim on the keyboard (the frontmost bar holds it).
    @State private var owner = UUID()

    private var typingFocused: Binding<Bool> {
        Binding(
            get: { live.keyboardShown && live.keyboardOwners.last == owner },
            set: { on in
                // Only the bar in front speaks for the keyboard: the one
                // under the full-screen page letting go of it is not the
                // user closing it.
                guard live.keyboardOwners.last == owner, on != live.keyboardShown else { return }
                live.keyboardShown = on
            }
        )
    }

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
    ]

    var body: some View {
        VStack(spacing: 0) {
            if moreShown {
                ScreenMoreKeys(live: live)
                    .transition(.opacity.combined(with: .move(edge: .bottom)))
                Divider().overlay(Theme.Surface.separator)
            }
            HStack(spacing: 0) {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 6) {
                        ScreenPasteButton(live: live, fill: floating ? keyFill : nil)
                        ForEach(ScreenModifier.allCases) { m in
                            ScreenModifierKey(live: live, modifier: m)
                        }
                        Rectangle()
                            .fill(Theme.Surface.separator)
                            .frame(width: 1, height: 18)
                            .padding(.horizontal, 2)
                        ForEach(Self.keys, id: \.key) { k in
                            ScreenBarKey(live: live, key: k.key, style: PressableStyle()) {
                                Group {
                                    if let s = k.symbol { Image(systemName: s) } else { Text(k.label) }
                                }
                                .font(.footnote.weight(.medium))
                                .foregroundStyle(Theme.Text.primary)
                                .frame(minWidth: 34)
                                .frame(height: 30)
                                .padding(.horizontal, 8)
                                .background(keyFill, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                            }
                        }
                    }
                    .padding(.leading, Theme.Spacing.gutter)
                    .padding(.trailing, 6)
                    .padding(.top, 8)
                    .padding(.bottom, 2)
                }
                Button {
                    Haptics.selection()
                    moreShown.toggle()
                } label: {
                    Image(systemName: moreShown ? "chevron.down" : "ellipsis")
                        .font(.footnote.weight(.semibold))
                        .foregroundStyle(moreShown ? Color.white : Theme.Text.primary)
                        .frame(width: 34, height: 30)
                        .background(moreShown ? Theme.accent : keyFill,
                                    in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                        .contentTransition(.symbolEffect(.replace))
                }
                .buttonStyle(.pressable)
                .accessibilityLabel(moreShown ? "Fewer Keys" : "More Keys")
                .padding(.trailing, Theme.Spacing.gutter)
                .padding(.top, 8)
                .padding(.bottom, 2)
            }

            // While dictating, the words take the row the field had.
            ZStack {
                HStack(spacing: 8) {
                    ScreenBarKey(live: live, key: "Backspace", style: ScreenGlyphStyle()) {
                        Image(systemName: "delete.left")
                    }
                    .accessibilityLabel("Delete")

                    keyboardButton
                        .background {
                            // The keyboard's way onto the computer, unseen:
                            // it only has to hold the keyboard up.
                            LiveTypingField(focused: typingFocused, onType: { live.type($0) }, onKey: { live.key($0) },
                                            onPaste: { live.pastePhoneClipboard() }, onRepeat: { live.rawKey($0) },
                                            onComposing: { composing = $0 })
                                .frame(width: 1, height: 1)
                                .opacity(0.02)
                                .allowsHitTesting(false)
                                .accessibilityHidden(true)
                        }

                    ScreenMicButton(live: live)

                    ScreenBarKey(live: live, key: "Enter", style: ScreenGlyphStyle()) {
                        Image(systemName: "return")
                    }
                    .accessibilityLabel("Return")

                    if let onHide {
                        Button {
                            Haptics.selection()
                            onHide()
                        } label: {
                            Image(systemName: "chevron.down")
                        }
                        .buttonStyle(ScreenGlyphStyle())
                        .accessibilityLabel("Hide keys")
                        .accessibilityIdentifier("screen.keysHide")
                    }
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
        .animation(Motion.snappy, value: moreShown)
        .modifier(ScreenBarSurface(floating: floating))
        .environment(\.screenKeyFill, keyFill)
        .onChange(of: live.dictation.isActive) { _, active in
            if active { live.keyboardShown = false }
        }
        .onAppear { live.claimKeyboard(owner) }
        .onDisappear { live.releaseKeyboard(owner) }
    }

    private var dictating: Bool { live.dictation.state != .idle }

    /// Opens and closes the phone's keyboard by hand; it also comes up by
    /// itself when a click on the Mac lands in a text field. While an
    /// input method composes, the button shows the word being composed.
    private var keyboardButton: some View {
        let up = typingFocused.wrappedValue
        return Button {
            Haptics.selection()
            live.toggleKeyboard()
        } label: {
            HStack(spacing: 6) {
                if up, !composing.isEmpty {
                    Text(composing)
                        .foregroundStyle(Theme.Text.primary)
                        .lineLimit(1)
                        .truncationMode(.head)
                } else {
                    Image(systemName: up ? "keyboard.chevron.compact.down" : (live.focusSecure ? "lock" : "keyboard"))
                        .contentTransition(.symbolEffect(.replace))
                    Text(up ? (live.focusSecure ? "Typing a password" : "Typing on the computer") : "Keyboard")
                        .lineLimit(1)
                }
            }
            .font(.subheadline)
            .foregroundStyle(up ? Theme.Text.secondary : Theme.Text.primary)
            .frame(maxWidth: .infinity)
            .frame(height: 36)
            .padding(.horizontal, 12)
            .background(keyFill, in: Capsule())
        }
        .buttonStyle(.pressable)
        .accessibilityLabel(up ? "Hide Keyboard" : "Show Keyboard")
    }
}

extension EnvironmentValues {
    /// The keys' fill on the keyboard bar (nil: the composer's).
    @Entry var screenKeyFill: Color? = nil
}

/// The keyboard bar's own surface: the page's under the Screen tab, a dark
/// glass panel floating over the picture on the full-screen page. Clear
/// glass let the desktop through: over a light window the panel went
/// white and its keys washed out, beside the dark keyboard under it.
private struct ScreenBarSurface: ViewModifier {
    let floating: Bool

    func body(content: Content) -> some View {
        if floating {
            content
                .floatingChrome(RoundedRectangle(cornerRadius: 22, style: .continuous),
                                tint: ScreenKeyboardBar.floatingTint, interactive: false)
        } else {
            content
                .background(Theme.Surface.background)
                .overlay(alignment: .top) { Divider().overlay(Theme.Surface.separator) }
        }
    }
}

/// The keyboard's way onto the computer: each character goes over as it
/// is typed, with nothing to send. Only text an input method is still
/// composing (pinyin, kana) stays here, so it is picked on the phone and
/// goes over once chosen. Delete is the computer's Backspace, and Return
/// its Enter.
///
/// The field is never empty: it holds an invisible zero-width space before
/// the caret. An empty field reads to the keyboard as the start of a
/// sentence, and keyboards (third-party ones especially, whatever the
/// field asks for) answer with Shift on — every letter typed after a
/// clear-out came out capitalised on the Mac. With something before the
/// caret the keyboard stays lowercase, and Delete always has something to
/// delete, so every keyboard sends it. A paste (the menu's, or ⌘V on a
/// hardware keyboard) is the phone's clipboard pasted there, whole, not
/// typed out key by key.
struct LiveTypingField: UIViewRepresentable {
    @Binding var focused: Bool
    let onType: (String) -> Void
    let onKey: (String) -> Void
    var onPaste: (() -> Bool)?
    /// A held hardware key repeating (sent as is, bar modifiers aside).
    var onRepeat: ((String) -> Void)?
    /// The text an input method is composing, "" when none.
    var onComposing: ((String) -> Void)?

    static let sentinel = "\u{200B}"

    func makeUIView(context: Context) -> Field {
        let field = Field()
        field.text = Self.sentinel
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
        field.forwarder.onCombo = onKey
        field.forwarder.onRepeat = onRepeat ?? onKey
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
        let forwarder = RemoteKeyForwarder()

        private static let commands = RemoteKeyMap.keyCommands(action: #selector(remoteKeyCommand(_:)), except: ["cmd+v"])
        override var keyCommands: [UIKeyCommand]? { markedTextRange == nil ? Self.commands : nil }

        @objc func remoteKeyCommand(_ command: UIKeyCommand) {
            if let combo = RemoteKeyMap.combo(for: command) { forwarder.onCombo?(combo) }
        }

        /// A hardware keyboard is the computer's keyboard: every key and
        /// shortcut goes over as a key press, and the computer's input
        /// method does any composing. Left to the phone: ⌘V (the phone's
        /// clipboard, pasted there) and keys for a word the phone's own
        /// input method is still composing.
        override func pressesBegan(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
            guard markedTextRange == nil else { return super.pressesBegan(presses, with: event) }
            let mine = presses.filter { $0.key == nil || RemoteKeyMap.isPaste($0.key) }
            let taken = forwarder.began(presses.subtracting(mine))
            let rest = presses.subtracting(taken)
            if !rest.isEmpty { super.pressesBegan(rest, with: event) }
        }

        override func pressesEnded(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
            forwarder.ended(presses)
            super.pressesEnded(presses, with: event)
        }

        override func pressesCancelled(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
            forwarder.ended(presses)
            super.pressesCancelled(presses, with: event)
        }

        override func resignFirstResponder() -> Bool {
            forwarder.stopAll()
            return super.resignFirstResponder()
        }

        override func deleteBackward() {
            // Only the placeholder space left: the delete is the computer's.
            if markedTextRange == nil, (text ?? "").replacingOccurrences(of: LiveTypingField.sentinel, with: "").isEmpty {
                onEmptyDelete?()
                reset()
            } else {
                super.deleteBackward()
            }
        }

        /// Back to just the placeholder, caret after it.
        func reset() {
            if text != LiveTypingField.sentinel { text = LiveTypingField.sentinel }
            let end = endOfDocument
            if let range = textRange(from: end, to: end), selectedTextRange != range { selectedTextRange = range }
        }

        override func becomeFirstResponder() -> Bool {
            reset()
            return super.becomeFirstResponder()
        }

        override func paste(_ sender: Any?) {
            if onPaste?() != true { super.paste(sender) }
        }
    }

    final class Coordinator: NSObject, UITextFieldDelegate {
        var parent: LiveTypingField

        init(parent: LiveTypingField) { self.parent = parent }

        /// Whatever the field holds once nothing is being composed has
        /// been typed: it goes over, and the field is back to just the
        /// placeholder space.
        @objc func changed(_ field: UITextField) {
            let raw = field.text ?? ""
            let typed = raw.replacingOccurrences(of: LiveTypingField.sentinel, with: "")
            guard field.markedTextRange == nil else {
                parent.onComposing?(typed)
                return
            }
            parent.onComposing?("")
            if typed.isEmpty {
                // The placeholder itself went (a keyboard that deletes on
                // its own terms): that was a Backspace.
                if !raw.contains(LiveTypingField.sentinel) { parent.onKey("Backspace") }
            } else {
                parent.onType(typed)
            }
            (field as? Field)?.reset()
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
            parent.onComposing?("")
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
    /// The room changes for reasons other than the keyboard (the laptop
    /// layout cuts it at the hinge): the picture always fits the room as it is.
    var followsRoom = false
    /// Where a see-through bar floating over the room's bottom starts
    /// (global): the picture is drawn under it, and laid out to show
    /// whole above it when it can.
    var underTop: CGFloat? = nil
    /// Where the room's use ends with the software keyboard down (global):
    /// the keys bar's top where it rests, or the home indicator's. The
    /// picture fills what is above it, aspect-fit and in the middle, and
    /// that is the shape "Fit to phone screen" asks for. Laid out in the
    /// whole room, the picture went under the keys bar and stopped short
    /// of the top bar's edge: a Duo's picture "only moved up" (2026-11-29
    /// 21:46). The software keyboard coming up still takes only the bottom.
    var restBottom: CGFloat? = nil
    /// The stage reaches under the side bars (the status bar, the camera):
    /// the picture stays clear of them, as far from both edges, and the
    /// margins beside it, under the bars too, are trackpad.
    var clearOfSides = false
    /// Its room is the shape "Fit to phone screen" asks the Mac for: off
    /// for the Screen tab's stage while the full page is over it.
    var tellsCanvas = true
    @Environment(\.displayScale) private var displayScale
    /// This stage, to the model's list of rooms (ScreenPhoneFit.rooms).
    @State private var stageID = UUID()
    /// The room it tells: the steady room, or the room as it is (`followsRoom`).
    @State private var canvas: CGSize = .zero
    /// The room as it was before the keyboard came up: only its width, or
    /// a taller room, replaces it.
    @State private var steady: CGSize = .zero
    /// Touch-mode taps still showing where they landed.
    @State private var tapMarks: [ScreenTapMark] = []

    private var aspect: CGFloat { Self.aspect(of: live) }

    /// Shows where a touch-mode tap landed; a pointer on the picture already says so.
    private func mark(_ page: CGPoint, secondary: Bool = false) {
        guard !live.mouseMode else { return }
        let m = ScreenTapMark(page: page, secondary: secondary)
        tapMarks.append(m)
        Task { @MainActor in
            try? await Task.sleep(for: .seconds(ScreenTapMark.life + 0.05))
            tapMarks.removeAll { $0.id == m.id }
        }
    }

    /// How the picture eases into a new shape (moving onto, or off, the
    /// display at the phone's shape): a morph on screen, strong ease-in-out.
    static let morph = Animation.timingCurve(0.77, 0, 0.175, 1, duration: 0.26)

    /// The desktop's shape (width over height); the old one while the
    /// picture moves to a display of another shape (ScreenLiveModel.shapeHold).
    @MainActor static func aspect(of live: ScreenLiveModel) -> CGFloat {
        if let hold = live.shapeHold, hold.width > 0, hold.height > 0 { return hold.width / hold.height }
        return pictureAspect(display: live.displaySize, drawn: live.drawnPictureSize)
    }

    /// The shape the picture is laid out at: the display's, unless the
    /// picture drawn is plainly another shape (the Mac still naming a
    /// display that went, frames of the one before): then the picture's
    /// own, so the box is the picture as drawn, no black in it, and a
    /// touch is the fraction of what is seen.
    nonisolated static func pictureAspect(display: CGSize, drawn: CGSize?) -> CGFloat {
        let known = display.width > 0 && display.height > 0
        if let drawn, drawn.width > 0, drawn.height > 0, !known || !ScreenPhoneFit.drawn(drawn, fits: display) {
            return drawn.width / drawn.height
        }
        return known ? display.width / display.height : 16 / 9
    }

    /// Where the picture shows in a `room` the stage fills (the box it
    /// shows through, in the middle), in the room's space.
    nonisolated static func pictureRect(_ aspect: CGFloat, in room: CGRect, scale: CGFloat) -> CGRect {
        let v = layout(aspect, room: room.size, steady: room.size, scale: scale).viewport
        return CGRect(x: room.midX - v.width / 2, y: room.midY - v.height / 2, width: v.width, height: v.height)
    }

    var body: some View {
        if interactive {
            // The stage owns the whole room. At 1× the picture sits in the
            // middle of it, letterboxed to the Mac's shape; as it is zoomed
            // the box it shows through grows with it, up to the room, so a
            // phone held upright stops looking at a strip of a magnified
            // desktop and sees as much of it as the screen can hold.
            //
            // The keyboard coming up takes the bottom of the room, nothing
            // else: the picture keeps its size and its zoom, laid out in the
            // room as it was, rising only into the band above it (see
            // `layout`), and the keyboard covers what is still under it.
            // Dragging brings that part up.
            // Laying it out in the shorter room shrank the 1× picture and
            // moved it, a zoom along with it.
            GeometryReader { room in
                let side = clearOfSides ? Self.side(room.safeAreaInsets) : 0
                // What the picture is laid out in: the room less a side
                // bar's width off both sides, so it stays in the middle.
                let inner = CGSize(width: max(0, room.size.width - 2 * side), height: room.size.height)
                let top = room.frame(in: .global).minY
                let open = Self.rested(Self.open(inner, maxY: room.frame(in: .global).maxY, underTop: underTop),
                                       top: top, restBottom: restBottom)
                let g = Self.layout(aspect, room: open, steady: Self.rested(followsRoom ? inner : steady, top: top, restBottom: restBottom),
                                    scale: zoom.scale)
                let fit = g.fit
                let viewport = g.viewport
                ZStack(alignment: .topLeading) {
                    layers
                        .frame(width: Self.whole(fit.width * zoom.scale, displayScale),
                               height: Self.whole(fit.height * zoom.scale, displayScale))
                        .offset(x: zoom.offset.width, y: zoom.offset.height)
                    if live.mouseMode, live.phoneDrawsPointer {
                        ScreenCursor(live: live, fit: fit, zoom: zoom, front: tellsCanvas)
                    }
                    if !tapMarks.isEmpty, live.displaySize.width > 0 {
                        ScreenTapMarks(marks: tapMarks, k: fit.width / live.displaySize.width * zoom.scale,
                                       ky: live.displaySize.height > 0 ? fit.height / live.displaySize.height * zoom.scale : nil, offset: zoom.offset)
                            .frame(width: viewport.width, height: viewport.height)
                    }
                }
                // Top-leading, never the default centre: the ZStack is as big
                // as the magnified page, and centring it in the box would hide
                // half the overflow above the top with no way to drag it down.
                .frame(width: viewport.width, height: viewport.height, alignment: .topLeading)
                .clipped()
                .overlay(alignment: .top) { ScreenFrozenBadge(frozen: live.frozen != nil && !live.unlockAtComputer).padding(.top, 10) }
                // A view, not a colour: a colour background runs into the
                // safe area its box touches. Fitted sideways with the keys
                // bar, the box (749.9 of a 750 room) met both sides' edges
                // and the picture's element grew to the screen's 874.
                .background { Color.black }
                .accessibilityElement(children: .ignore)
                .accessibilityLabel("Computer screen")
                .accessibilityIdentifier("screen.stage")
                #if DEBUG
                .accessibilityValue("video link \(live.debugVideoLinks) room \(VideoLog.text(room.size)) laid \(VideoLog.text(g.room)) fit \(VideoLog.text(fit)) viewport \(VideoLog.text(viewport)) zoom \(String(format: "%.3f", zoom.scale)) aspect \(String(format: "%.4f", aspect))\(tellsCanvas ? " tells canvas" : "")")
                #endif
                .frame(width: g.room.width, height: g.room.height)
                .offset(y: -g.lift)
                .frame(width: room.size.width, height: room.size.height, alignment: .top)
                .clipped()
                #if DEBUG
                // The room the picture fills, from the room's top, for a UI
                // test to measure the picture against (ScreenTopBandUITests):
                // behind the picture, which stays the one hit there. Not the
                // Screen tab's under the full page: its room isn't shown.
                .background(alignment: .topLeading) {
                    if tellsCanvas {
                        Color.black.opacity(0.01)
                            .frame(width: inner.width, height: open.height)
                            .offset(x: side)
                            .accessibilityElement()
                            .accessibilityLabel(Text(verbatim: "room"))
                            .accessibilityIdentifier("screen.room")
                            .allowsHitTesting(false)
                    }
                }
                #endif
                // One touch view over the whole room, the box at `origin` in
                // it, so finger and picture agree. The black beside or below
                // the picture takes a pinch, and a trackpad's moves (its own,
                // not where the finger is), as the picture does, up to the
                // screen's edges (`clearOfSides`). With one window shown
                // that black is most of the screen sideways: a pinch landing
                // on it, or on it and the picture, did nothing (Discord: Been).
                .overlay(alignment: .topLeading) {
                    let origin = Self.boxOrigin(viewport, room: room.size, top: g.top)
                    ZStack(alignment: .topLeading) {
                        #if DEBUG
                        // The black left of a narrow picture, for a UI test
                        // to pinch on; touches go through to the surface.
                        if origin.x > 60 {
                            Color.black.opacity(0.01)
                                .frame(width: origin.x, height: viewport.height)
                                .offset(y: origin.y)
                                .accessibilityElement()
                                .accessibilityLabel(Text(verbatim: "margin"))
                                .accessibilityIdentifier("screen.debugMargin")
                                .allowsHitTesting(false)
                        }
                        // What was sent, readable on the full page too (the
                        // root's copies are under its cover there).
                        VStack {
                            Text(verbatim: "clicks \(live.debugClicks)").accessibilityIdentifier("screen.debugClicks")
                            Text(verbatim: "scrolls \(live.debugScrolls)").accessibilityIdentifier("screen.debugScrolls")
                            if tellsCanvas {
                                Text(verbatim: "click \(live.debugLastClick)").accessibilityIdentifier("screen.debugLastClick")
                            }
                        }
                        .font(.system(size: 4)).opacity(0.01).allowsHitTesting(false)
                        #endif
                        PageTouchSurface(size: fit, pageSize: live.displaySize, zoom: $zoom, viewport: viewport, origin: origin,
                                         covered: g.covered, longPress: true, pointer: live.mouseMode ? { live.cursor } : nil,
                                         tapDrag: true, mouse: true, anchorDrag: true, perAxis: true, onEvent: handle)
                        if live.mouseMode, live.bound, fit.width > 0 {
                            // Along the screen's right edge, where the thumb
                            // looks for it, beside the box above the
                            // keyboard: at the edge of a narrow window's
                            // picture it sat mid-screen, unseen at rest.
                            ScreenScrollStrip(live: live, k: live.displaySize.width / fit.width / zoom.scale)
                                .frame(height: max(min(viewport.height - g.covered, room.size.height - origin.y), 0))
                                .offset(x: Self.stripX(room: room.size.width, side: side), y: max(origin.y, 0))
                        }
                    }
                    .frame(width: room.size.width, height: room.size.height, alignment: .topLeading)
                }
                .onChange(of: inner, initial: true) { [open, side, top] _, size in
                    let turned = steady != .zero && size.width != steady.width
                    if turned { live.screenResized() }
                    if followsRoom || steady.width != size.width || size.height > steady.height { steady = size }
                    canvas = Self.rested(followsRoom ? size : steady, top: top, restBottom: restBottom)
                    tellCanvas()
                    let shown = CGSize(width: size.width, height: min(size.height, open.height))
                    let kept = Self.rested(followsRoom ? size : steady, top: top, restBottom: restBottom)
                    let l = Self.layout(aspect, room: shown, steady: kept, scale: zoom.scale)
                    Log.view.info("screen stage: room \(VideoLog.text(size))\(side > 0 ? " sides \(Int(side))" : "") steady \(VideoLog.text(steady)) picture \(VideoLog.text(CGSize(width: Self.whole(l.fit.width * zoom.scale, displayScale), height: Self.whole(l.fit.height * zoom.scale, displayScale)))) top \(String(format: "%.1f", l.top)) lift \(String(format: "%.1f", l.lift)) covered \(String(format: "%.1f", l.covered)) zoom \(String(format: "%.2f", zoom.scale))\(followsRoom ? " follows" : "")\(shown.height < size.height ? " open \(Int(shown.height))" : "")")
                    // The room changed shape (the phone turned): a zoom
                    // measured in the old one no longer lines up.
                    if turned, zoom.scale != 1 { zoom = PageZoom(); return }
                    // The keyboard went down: what it covered must be
                    // picture again, not black.
                    let now = Self.layout(aspect, room: shown, steady: kept, scale: zoom.scale)
                    let floor = now.viewport.height - now.covered - now.fit.height * zoom.scale
                    if zoom.offset.height < floor { zoom.offset.height = min(0, floor) }
                }
                // The keys bar shown or hidden: the room the picture fills
                // changes shape, and so does the one the Mac is asked for.
                .onChange(of: restBottom) { [top, inner] _, rest in
                    canvas = Self.rested(followsRoom ? inner : steady, top: top, restBottom: rest)
                    tellCanvas()
                }
                // How big the picture is shown: the Mac sends no more.
                .task(id: CGSize(width: fit.width * zoom.scale * displayScale, height: fit.height * zoom.scale * displayScale)) {
                    live.noteView(CGSize(width: fit.width * zoom.scale * displayScale, height: fit.height * zoom.scale * displayScale))
                }
            }
            .transaction { if $0.animation != Self.morph { $0.animation = nil } }
            .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillShowNotification)) { Self.logKeyboard("shows", $0, live) }
            .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillHideNotification)) { Self.logKeyboard("hides", $0, live) }
            .onChange(of: live.rtcActive) { _, on in Log.view.info("screen video: link \(on ? "active" : "inactive")") }
            .onChange(of: drewTrack) { _, now in Log.view.info("screen video: \(now == nil ? "still picture shown" : "video shown over the still")") }
            .onChange(of: tellsCanvas) { tellCanvas() }
            .onDisappear { live.dropPhoneCanvas(stageID) }
        } else {
            Color.clear
                .aspectRatio(aspect, contentMode: .fit)
                .frame(maxWidth: .infinity)
                .overlay { layers }
                .clipped()
                .background(Color.black)
                .transaction { if $0.animation != Self.morph { $0.animation = nil } }
        }
    }

    /// Tells the model this stage's room, or (under the full page) that it
    /// has none to tell.
    private func tellCanvas() {
        if tellsCanvas, canvas != .zero { live.notePhoneCanvas(canvas, from: stageID) } else { live.dropPhoneCanvas(stageID) }
    }

    /// Where the picture's box sits in a room `room` wide and tall: in the
    /// middle across, `top` down.
    nonisolated static func boxOrigin(_ viewport: CGSize, room: CGSize, top: CGFloat) -> CGPoint {
        CGPoint(x: (room.width - viewport.width) / 2, y: top)
    }

    /// The scroll strip's left edge: at the room's right edge, clear of a
    /// side bar.
    static func stripX(room width: CGFloat, side: CGFloat) -> CGFloat {
        max(0, width - side - ScreenScrollStrip.width)
    }

    /// How far in from each side the picture keeps, clear of a side's
    /// safe area: the wider one, so it stays in the middle.
    nonisolated static func side(_ insets: EdgeInsets) -> CGFloat {
        max(0, insets.leading, insets.trailing)
    }

    /// The part of a room `size` (its bottom at `maxY`, global) above a
    /// bar floating from `underTop`.
    /// A room `size` whose top is at `top` (global), cut at `restBottom`:
    /// what is above where the keys bar rests (ScreenStage.restBottom).
    nonisolated static func rested(_ size: CGSize, top: CGFloat, restBottom: CGFloat?) -> CGSize {
        guard let restBottom else { return size }
        return CGSize(width: size.width, height: max(0, min(size.height, restBottom - top)))
    }

    nonisolated static func open(_ size: CGSize, maxY: CGFloat, underTop: CGFloat?) -> CGSize {
        guard let underTop else { return size }
        return CGSize(width: size.width, height: min(size.height, max(0, size.height - max(0, maxY - underTop))))
    }

    struct Layout {
        /// The room the picture is laid out in: the steady one while the
        /// keyboard has taken the bottom of the real one.
        var room: CGSize
        var fit: CGSize
        var viewport: CGSize
        /// How much of the box's bottom the keyboard hides.
        var covered: CGFloat
        /// How far the box rises from the middle of `room`: the keyboard
        /// took the bottom, and the band above the picture gives way first.
        var lift: CGFloat = 0
        /// Where the box's top sits in `room`.
        var top: CGFloat { (room.height - viewport.height) / 2 - lift }
    }

    /// The picture keeps its size and zoom as the keyboard comes up, but
    /// not a place under the keyboard: it rises into the band above it
    /// until that is used up, and only then does the keyboard cover it. On
    /// an iPad the screen's sheet loses most of its height to the keyboard,
    /// and the picture, kept in the middle of the room it had, ended up
    /// wholly under it: the sheet showed only the black band above (Discord:
    /// Crispin).
    nonisolated static func layout(_ aspect: CGFloat, room: CGSize, steady: CGSize, scale: CGFloat) -> Layout {
        let laid = steady.width == room.width && steady.height > room.height ? steady : room
        let fit = fit(aspect, in: laid)
        let viewport = CGSize(width: min(laid.width, fit.width * scale), height: min(laid.height, fit.height * scale))
        let middle = (laid.height - viewport.height) / 2
        let lift = min(middle, max(0, middle + viewport.height - room.height))
        return Layout(room: laid, fit: fit, viewport: viewport,
                      covered: max(0, middle - lift + viewport.height - room.height), lift: lift)
    }

    private static func logKeyboard(_ what: String, _ note: Notification, _ live: ScreenLiveModel) {
        let end = (note.userInfo?[UIResponder.keyboardFrameEndUserInfoKey] as? NSValue)?.cgRectValue ?? .zero
        Log.view.info("screen keyboard \(what): frame \(Int(end.minX)),\(Int(end.minY)) \(Int(end.width))×\(Int(end.height)) shown=\(live.keyboardShown) auto=\(live.keyboardIsAuto)")
    }

    /// What a touch on the stage does to the computer.
    private func handle(_ event: PageTouchSurface.Event) {
        switch event {
        case .tap(let p):
            Haptics.impact(.light)
            mark(p)
            live.click(at: p)
        case .longPress(let p):
            // The hold already buzzed as it armed.
            mark(p, secondary: true)
            live.rightClick(at: p)
        case .secondaryTap(let p):
            Haptics.impact(.medium)
            mark(p, secondary: true)
            live.rightClick(at: p)
        case .scroll(let at, let by):
            live.scroll(at: at, by: by)
        case .move(let p):
            live.move(to: p)
        case .holdArmed:
            Haptics.impact(.medium)
        case .press(let p):
            live.pointerDown(at: p)
        case .release(let p):
            live.pointerUp(at: p)
        case .selectStart(let p):
            live.pointerDown(at: p, fresh: true)
        }
    }

    /// A length in whole pixels. The picture's box is placed at a fraction
    /// of a point as the keyboard lifts it, and a length in part pixels
    /// rounds to a different size at each place: the video view was resized
    /// by half a point, and a resized RTCMTLVideoView is blank until the
    /// next frame, which a still desktop never sends (Discord: Crispin).
    nonisolated static func whole(_ length: CGFloat, _ scale: CGFloat) -> CGFloat {
        guard scale > 0 else { return length }
        return (length * scale).rounded() / scale
    }

    /// The picture at 1×: as wide as the room allows, or as tall.
    nonisolated static func fit(_ aspect: CGFloat, in room: CGSize) -> CGSize {
        guard room.width > 0, room.height > 0 else { return .zero }
        if room.width / room.height > aspect {
            return CGSize(width: room.height * aspect, height: room.height)
        }
        return CGSize(width: room.width, height: room.width / aspect)
    }

    /// The video this stage's own surface has drawn a frame of. A stage
    /// that comes up on a link already playing (the conversation picked in
    /// the sidebar, the picture-in-picture opened full) gets a new surface,
    /// which draws nothing until the computer sends a frame, and a still
    /// screen sends none: the last still stays under it until then, never
    /// a black box.
    @State private var drewTrack: ObjectIdentifier?

    @ViewBuilder private var layers: some View {
        let track = live.videoTrack
        let drawn = live.rtcActive && track.map { ObjectIdentifier($0) == drewTrack } == true
        ZStack {
            if let frame = live.frame, !drawn {
                Image(uiImage: frame).resizable()
            }
            if let track {
                RTCVideoSurface(track: track, onSize: { live.noteDrawn($0) }) {
                    live.videoReady = true
                    drewTrack = ObjectIdentifier(track)
                }
                .opacity(drawn ? 1 : 0)
            }
        }
    }
}

// MARK: - Frozen picture

/// Says the picture stopped while the computer is still sending, so a frozen
/// picture never passes for a still screen (ScreenFreezeWatch). It goes away
/// once the picture moves again; one that lasts is rebuilt by the model.
struct ScreenFrozenBadge: View {
    let frozen: Bool
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        Group {
            if frozen {
                HStack(spacing: 6) {
                    ProgressView().controlSize(.mini).tint(.white)
                    Text("Picture stalled").font(.caption.weight(.medium)).foregroundStyle(.white)
                }
                .padding(.horizontal, 10)
                .padding(.vertical, 5)
                .background(.black.opacity(0.62), in: Capsule())
                .accessibilityIdentifier("screen.frozen")
                .transition(reduceMotion ? .opacity : .opacity.combined(with: .scale(scale: 0.94, anchor: .top)))
            }
        }
        .animation(.timingCurve(0.23, 1, 0.32, 1, duration: frozen ? 0.2 : 0.15), value: frozen)
        .allowsHitTesting(false)
    }
}

// MARK: - Button style

/// The microphone: tap to start dictating. Lit while listening.
/// The phone's clipboard, pasted on the Mac. Sits first in the key row:
/// the one key the Mac's keyboard cannot offer. Whether there is anything
/// to paste is known without reading the pasteboard (no system notice).
struct ScreenPasteButton: View {
    let live: ScreenLiveModel
    /// The bar's key fill (the floating panel): Paste is a key like the
    /// others there, its glyph the accent; nil keeps the accent chip.
    var fill: Color? = nil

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
            .foregroundStyle(fill == nil ? Theme.accent : hasText ? Theme.accent : Theme.Text.tertiary)
            .frame(height: 30)
            .padding(.horizontal, 10)
            .background(fill ?? Theme.accent.opacity(0.12), in: RoundedRectangle(cornerRadius: 8, style: .continuous))
        }
        .buttonStyle(.pressable)
        .disabled(!live.bound || !hasText)
        // On the panel an empty clipboard dims the word, not the key: a
        // see-through key in a row of solid ones read as a hole.
        .opacity(hasText || fill != nil ? 1 : 0.45)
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

/// A key on the bar: a tap sends it; held, a key that repeats on a Mac
/// (arrows, Tab, Delete, Return) streams until let go.
struct ScreenBarKey<Label: View, Style: ButtonStyle>: View {
    let live: ScreenLiveModel
    let key: String
    let style: Style
    @ViewBuilder let label: () -> Label

    @State private var repeater = ScreenKeyRepeater()

    var body: some View {
        Button {
            guard repeater.takeTap() else { return }
            Haptics.selection()
            live.key(key)
        } label: { label() }
        .buttonStyle(ScreenRepeatStyle(base: style) { on in
            guard ScreenKeyRepeater.repeats(key) else { return }
            repeater.pressed(on, live: live, key: key)
        })
        .onDisappear { repeater.stop() }
    }
}

struct ScreenGlyphStyle: ButtonStyle {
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
