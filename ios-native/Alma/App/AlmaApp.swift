import SwiftUI

@main
struct AlmaApp: App {
    @State private var app = AppModel()
    @Environment(\.scenePhase) private var scenePhase
    @AppStorage("appearance") private var appearance = "system"

    var body: some Scene {
        WindowGroup {
            RootView()
                .environment(app)
                .preferredColorScheme(appearance == "light" ? .light : appearance == "dark" ? .dark : nil)
                .onOpenURL { url in
                    if let link = PairingLink.parse(url.absoluteString) { app.pendingPairingLink = link }
                }
        }
        .onChange(of: scenePhase) { _, phase in
            if phase == .active { app.resume() }
        }
    }
}
