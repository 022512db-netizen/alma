import SwiftUI

struct RootView: View {
    @Environment(AppModel.self) private var app

    var body: some View {
        @Bindable var app = app
        Group {
            if app.pairing == nil {
                PairingView()
            } else {
                // A new identity per Mac: the stack and any sheet on it
                // belong to the Mac being left.
                ThreadsView()
                    .id(app.pairing?.id)
            }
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
