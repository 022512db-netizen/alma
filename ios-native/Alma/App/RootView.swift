import SwiftUI

struct RootView: View {
    @Environment(AppModel.self) private var app

    var body: some View {
        @Bindable var app = app
        Group {
            #if DEBUG
            if let screen = ProcessInfo.processInfo.environment["ALMA_DEV_SCREEN"], screen.hasPrefix("msg") {
                DevMessageSurfaces(screen: screen)
            } else if app.pairing == nil {
                PairingView()
            } else {
                ThreadsView()
                    .id(app.pairing?.id)
            }
            #else
            if app.pairing == nil {
                PairingView()
            } else {
                // A new identity per Mac: the stack and any sheet on it
                // belong to the Mac being left.
                ThreadsView()
                    .id(app.pairing?.id)
            }
            #endif
        }
        .foregroundStyle(Theme.Text.primary)
        .background(Theme.Surface.background.ignoresSafeArea())
        .overlay(alignment: .top) {
            ZStack(alignment: .top) {
                ReconnectingNote()
                LocalRouteNote()
            }
        }
        .alert("Connect Alma to this computer?", isPresented: Binding(get: { app.pendingPairingLink != nil }, set: { if !$0 { app.pendingPairingLink = nil } })) {
            Button("Connect") {
                if let l = app.pendingPairingLink { try? app.pair(with: l) }
                app.pendingPairingLink = nil
            }
            Button("Cancel", role: .cancel) { app.pendingPairingLink = nil }
        } message: {
            if let l = app.pendingPairingLink {
                Text("\(l.host)\n\(l.e2e ? "End-to-end encrypted." : "Not end-to-end encrypted.")")
            }
        }
    }
}

#if DEBUG
/// Screenshot stand-ins for what a long press shows, which the simulator
/// cannot trigger: ALMA_DEV_SCREEN=msgpreview | msgselect.
private struct DevMessageSurfaces: View {
    let screen: String
    @State private var selecting = true

    private static let answer = """
    ## Why the build failed

    The linker could not find `libsqlite3` because the **deployment target** moved to iOS 17 while the vendored framework still ships an iOS 15 slice.

    1. Rebuild the framework with `BUILD_LIBRARY_FOR_DISTRIBUTION=YES`.
    2. Clean the derived data folder.
    3. Archive again.

    If the error persists, check that the framework search path points at the new build rather than the cached one under `Carthage/Build`. The rest of the log is noise from the Swift package resolver retrying its fetch, which you can ignore.

    Once it links, run the unit tests on a device as well: the simulator slice hides a missing arm64 symbol that only shows up on hardware.
    """

    var body: some View {
        ZStack {
            Theme.Surface.background.ignoresSafeArea()
            if screen == "msgsource", let path = ProcessInfo.processInfo.environment["ALMA_DEV_SOURCE_FILE"],
               let text = try? String(contentsOfFile: path, encoding: .utf8) {
                NavigationStack {
                    SourceView(text: text, language: "ini")
                        .navigationTitle((path as NSString).lastPathComponent)
                        .navigationBarTitleDisplayMode(.inline)
                }
            }
            if screen == "msgpreview" {
                Color.black.opacity(0.25).ignoresSafeArea()
                VStack(spacing: 24) {
                    MessagePreview(text: "Can you check why the iOS archive fails?", user: true)
                        .clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
                    MessagePreview(text: Self.answer, user: false)
                        .clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
                }
            }
        }
        .sheet(isPresented: .constant(screen == "msgselect")) {
            SelectTextSheet(text: Self.answer)
        }
    }
}
#endif

/// A small note while the link to the Mac is down. Every page keeps what
/// it last showed underneath; this only says it may be out of date and
/// that the phone is already working on it. A tap retries now.
private struct ReconnectingNote: View {
    @Environment(AppModel.self) private var app
    @State private var shown = false
    /// When the current drop began. Blips of "up" shorter than the grace
    /// below don't end it: a socket that opens and closes again each
    /// redial would otherwise restart the wait forever.
    @State private var downSince: Date?

    /// Down: the app's own link, or the agents' socket after it was up.
    private var down: Bool {
        guard app.pairing != nil else { return false }
        switch app.status {
        case .offline, .connecting: return true
        case .online, .unpaired: break
        }
        if let agents = app.agents, agents.available == true, !agents.connected { return true }
        return false
    }

    var body: some View {
        ZStack {
            if shown {
                // One short line: it may stay a while.
                HStack(spacing: 8) {
                    ProgressView().controlSize(.mini)
                    Text(app.status == .connecting ? "Connecting…" : "Connection lost")
                        .font(.footnote.weight(.semibold))
                    + Text(app.status == .connecting ? "" : " · Reconnecting")
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                }
                .foregroundStyle(Theme.Text.primary)
                .lineLimit(1)
                .padding(.leading, 12)
                .padding(.trailing, 14)
                .padding(.vertical, 8)
                .floatingChrome(Capsule(), interactive: false)
                // Under the navigation bar, clear of its title and buttons.
                .padding(.top, 58)
                .contentShape(Capsule())
                .onTapGesture { app.resume() }
                .transition(.move(edge: .top).combined(with: .opacity).combined(with: .scale(scale: 0.9, anchor: .top)))
                .accessibilityElement(children: .combine)
                .accessibilityAddTraits(.isButton)
                .accessibilityHint("Retries now")
            }
        }
        .animation(.spring(response: 0.45, dampingFraction: 0.8), value: shown)
        // A tunnel moving between the relay and the LAN is back within a
        // second or two: only a drop that lasts gets a note.
        .task(id: down) {
            if down {
                let since = downSince ?? .now
                downSince = since
                let wait = 2 - Date().timeIntervalSince(since)
                if wait > 0 { try? await Task.sleep(for: .seconds(wait)) }
                if !Task.isCancelled { shown = true }
            } else {
                try? await Task.sleep(for: .seconds(1.5))
                guard !Task.isCancelled else { return }
                downSince = nil
                shown = false
            }
        }
    }
}

/// A short note when the link to the Mac leaves the relay for the local
/// network: same Mac, a shorter road. It drops in under the status bar and
/// leaves on its own.
private struct LocalRouteNote: View {
    @Environment(AppModel.self) private var app
    @State private var shown: Date?

    var body: some View {
        ZStack {
            if shown != nil {
                HStack(spacing: 10) {
                    Image(systemName: "wifi")
                        .font(.subheadline.weight(.semibold))
                        .symbolEffect(.variableColor.iterative, options: .nonRepeating)
                    VStack(alignment: .leading, spacing: 1) {
                        Text("On your local Wi-Fi")
                            .font(.subheadline.weight(.semibold))
                        Text("Straight to your computer. Faster and smoother.")
                            .font(.caption)
                            .foregroundStyle(.secondary)
                    }
                }
                .foregroundStyle(Theme.Text.primary)
                .padding(.leading, 16)
                .padding(.trailing, 20)
                .padding(.vertical, 10)
                .floatingChrome(Capsule(), interactive: false)
                .padding(.top, 6)
                .onTapGesture { withAnimation(Motion.snappy) { shown = nil } }
                .transition(.move(edge: .top).combined(with: .opacity).combined(with: .scale(scale: 0.9, anchor: .top)))
                .accessibilityElement(children: .combine)
            }
        }
        .animation(.spring(response: 0.45, dampingFraction: 0.78), value: shown)
        #if DEBUG
        .task {
            // The note for a simulator run: ALMA_DEV_ROUTE_NOTE=1.
            guard ProcessInfo.processInfo.environment["ALMA_DEV_ROUTE_NOTE"] != nil else { return }
            try? await Task.sleep(for: .seconds(2))
            app.movedToLocal = .now
        }
        #endif
        .onChange(of: app.movedToLocal) { _, at in
            guard let at else { return }
            shown = at
            Haptics.selection()
            Task {
                try? await Task.sleep(for: .seconds(ProcessInfo.processInfo.environment["ALMA_DEV_ROUTE_NOTE"] != nil ? 60 : 3.2))
                if shown == at { shown = nil }
            }
        }
    }
}

