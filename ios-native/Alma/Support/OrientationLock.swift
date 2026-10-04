// The app is portrait-only, except the full-screen Mac screen, which may
// turn with the phone: a desktop is wider than it is tall, and on its side
// the phone shows it at twice the size. UIKit asks the app delegate what
// the window may show; this is that answer, widened by the one page that
// wants more and narrowed back when it goes.

import UIKit

@MainActor
enum OrientationLock {
    private(set) static var mask: UIInterfaceOrientationMask = .portrait

    static func allow(_ m: UIInterfaceOrientationMask) {
        guard m != mask else { return }
        mask = m
        for scene in UIApplication.shared.connectedScenes.compactMap({ $0 as? UIWindowScene }) {
            noteChange(in: scene)
            // Back to portrait-only: a phone lying on its side turns
            // upright now rather than on its next move.
            if m == .portrait {
                scene.requestGeometryUpdate(.iOS(interfaceOrientations: .portrait))
            }
        }
    }

    /// Every controller on show re-answers, the presented one included: a
    /// full-screen cover is what UIKit asks, not the root beneath it.
    private static func noteChange(in scene: UIWindowScene) {
        for window in scene.windows {
            var vc = window.rootViewController
            while let v = vc {
                v.setNeedsUpdateOfSupportedInterfaceOrientations()
                vc = v.presentedViewController
            }
        }
    }

    /// What the window shows right now, read from the scene rather than a
    /// size class a view may still hold from before the turn.
    static var isSideways: Bool {
        UIApplication.shared.connectedScenes
            .compactMap { ($0 as? UIWindowScene)?.effectiveGeometry.interfaceOrientation }
            .first?.isLandscape ?? false
    }

    /// Turn the interface now, whatever the phone's rotation lock says: the
    /// rotate button on the Mac screen, and screenshot runs on a simulator
    /// nobody rotates.
    static func request(_ m: UIInterfaceOrientationMask) {
        for scene in UIApplication.shared.connectedScenes.compactMap({ $0 as? UIWindowScene }) {
            noteChange(in: scene)
            scene.requestGeometryUpdate(.iOS(interfaceOrientations: m)) { err in
                NSLog("[OrientationLock] request failed: %@", err.localizedDescription)
            }
        }
    }
}
