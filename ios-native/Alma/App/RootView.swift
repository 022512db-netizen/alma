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
        .alert("Connect this iPhone to Alma?", isPresented: Binding(get: { app.pendingPairingLink != nil }, set: { if !$0 { app.pendingPairingLink = nil } })) {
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
