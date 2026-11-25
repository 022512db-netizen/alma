import SwiftUI
import UIKit

@main
struct AlmaApp: App {
    @UIApplicationDelegateAdaptor(AppDelegate.self) private var delegate
    @State private var app: AppModel
    @Environment(\.scenePhase) private var scenePhase
    @AppStorage("appearance") private var appearance = "system"

    init() {
        // First: this launch is counted before anything else can hang it.
        _ = LaunchGuard.shared
        #if DEBUG
        // A screen test starts with the keys shut, whatever the last run left.
        if ProcessInfo.processInfo.environment.keys.contains(where: { $0.hasPrefix("ALMA_DEV_SCREEN") }) {
            UserDefaults.standard.removeObject(forKey: "screen.keysShown")
        }
        #endif
        let model = AppModel()
        _app = State(initialValue: model)
        // The delegate exists before any view does; push callbacks route here.
        AppDelegate.app = model
        // Observe the keyboard before anything can raise it, so hideKeyboard() knows.
        KeyboardPresence.shared.start()
        DictationEngine.migrate()
        #if DEBUG
        DevIntent.runFromEnvironment()
        #endif
    }

    var body: some Scene {
        WindowGroup {
            RootView()
                .environment(app)
                .preferredColorScheme(Appearance.scheme(appearance))
                .onAppear {
                    Appearance.apply(appearance)
                    #if DEBUG
                    // Pair a simulator run without the confirm alert: ALMA_DEV_PAIR=<alma://connect link>.
                    if let raw = ProcessInfo.processInfo.environment["ALMA_DEV_PAIR"], let link = PairingLink.parse(raw) { try? app.pair(with: link) }
                    // ALMA_DEV_ORIENTATION=landscape|landscape-left: held
                    // sideways (a Duo's rail, a phone on its side), on a
                    // simulator nobody can rotate headless.
                    if let side = ProcessInfo.processInfo.environment["ALMA_DEV_ORIENTATION"],
                       side.hasPrefix("landscape") {
                        let mask: UIInterfaceOrientationMask = side == "landscape-left" ? .landscapeLeft : .landscapeRight
                        // Once the scene is up: asked as it connects, UIKit
                        // leaves a phone upright.
                        Task { @MainActor in
                            try? await Task.sleep(for: .milliseconds(800))
                            for scene in UIApplication.shared.connectedScenes.compactMap({ $0 as? UIWindowScene }) {
                                scene.requestGeometryUpdate(.iOS(interfaceOrientations: mask))
                            }
                        }
                    }
                    #endif
                }
                .onChange(of: appearance) { _, raw in Appearance.apply(raw) }
                .onOpenURL { url in
                    if let link = PairingLink.parse(url.absoluteString) {
                        app.pendingPairingLink = link
                    } else if url.scheme == "alma", url.host == "share" {
                        app.takeShares()
                    } else if url.scheme == "alma", url.host == "thread", let id = url.pathComponents.dropFirst().first, id != "new" {
                        // A tapped `alma://thread/<id>` link in a message.
                        app.requestedThreadId = id
                    }
                }
        }
        .commands { AlmaCommands(app: app) }
        .onChange(of: scenePhase) { _, phase in
            if phase == .active { app.resume(); app.takeShares() }
            switch phase {
            case .active: LaunchGuard.shared.sceneActive()
            case .background: LaunchGuard.shared.sceneLeft(toBackground: true)
            default: LaunchGuard.shared.sceneLeft(toBackground: false)
            }
        }
    }
}

/// The theme setting lives in UserDefaults; `preferredColorScheme` on the
/// root only reaches the root's own presentation, so a sheet that is open
/// while the reader flips the switch (Settings itself, most of the time)
/// would stay in the old scheme. Overriding the window's style reaches
/// every presentation at once, including sheets opened later and the
/// keyboard.
enum Appearance {
    static func scheme(_ raw: String) -> ColorScheme? {
        switch raw {
        case "light": .light
        case "dark": .dark
        default: nil
        }
    }

    @MainActor static func apply(_ raw: String) {
        let style: UIUserInterfaceStyle = switch raw {
        case "light": .light
        case "dark": .dark
        default: .unspecified
        }
        for scene in UIApplication.shared.connectedScenes.compactMap({ $0 as? UIWindowScene }) {
            for window in scene.windows {
                if window.overrideUserInterfaceStyle != style { window.overrideUserInterfaceStyle = style }
                // A presented sheet carries its own override (SwiftUI pins
                // the scheme it was presented under), so the window's
                // change alone would leave it in the old scheme.
                var vc = window.rootViewController
                while let v = vc {
                    if v.overrideUserInterfaceStyle != style { v.overrideUserInterfaceStyle = style }
                    vc = v.presentedViewController
                }
            }
        }
    }
}
