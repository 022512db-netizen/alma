// The app is portrait-only on a phone-width window, except the full-screen
// Mac screen, which may turn with the phone: a desktop is wider than it is
// tall, and on its side the phone shows it at twice the size. UIKit asks
// the app delegate what the window may show; this is that answer, widened
// by the one page that wants more and narrowed back when it goes.
//
// A window of regular width is free to turn every way: an iPad, and the
// inner display of an iPhone Duo, which lies landscape when it is open. The
// size class decides, not the idiom: the Duo is an iPhone either way, and
// folding it hands the same window to the narrow outer display.

import UIKit

@MainActor
enum OrientationLock {
    /// What the phone-width pages allow (see `supported`).
    private(set) static var mask: UIInterfaceOrientationMask = .portrait

    /// The window's answer: everything for a regular-width window, else
    /// what the pages on show allow.
    static func supported(for window: UIWindow?) -> UIInterfaceOrientationMask {
        if let window { watchHinge(on: window) }
        return isFree(window?.windowScene) ? .all : mask
    }

    /// A window that turns freely: regular width (iPad, iPhone Duo open).
    /// The iPad stays free in a compact Slide Over or split too, as before.
    static func isFree(_ scene: UIWindowScene?) -> Bool {
        if UIDevice.current.userInterfaceIdiom == .pad { return true }
        // An iPhone Duo opening: UIKit asks while the window is still the
        // outer display's compact one, and a portrait answer then turned
        // the inner display upright under a phone held sideways.
        if hingeOpen { return true }
        guard let scene else { return false }
        return scene.traitCollection.horizontalSizeClass == .regular
    }

    /// Whether an iPhone Duo's hinge is open at all (partly or flat).
    private(set) static var hingeOpen = false
    private static var hingeWatched = Set<ObjectIdentifier>()

    /// Follows the hinge from the window, so the answer above is ready
    /// before the window moves to the inner display.
    private static func watchHinge(on window: UIWindow) {
        guard #available(iOS 27.1, *), hingeWatched.insert(ObjectIdentifier(window)).inserted else { return }
        window.addInteraction(UIHingeInteraction { _, update in
            let open = update.hinge.map { $0.status == .partiallyOpen || $0.status == .fullyOpen } ?? false
            guard open != hingeOpen else { return }
            hingeOpen = open
            for scene in UIApplication.shared.connectedScenes.compactMap({ $0 as? UIWindowScene }) { noteChange(in: scene) }
        })
    }

    /// The window's width class changed (an iPhone Duo folded or opened):
    /// UIKit asks again what it may show. Folded back to the outer display,
    /// a phone held sideways turns upright unless a page allows otherwise.
    static func sizeClassChanged() {
        for scene in UIApplication.shared.connectedScenes.compactMap({ $0 as? UIWindowScene }) {
            noteChange(in: scene)
            if !isFree(scene), mask == .portrait {
                scene.requestGeometryUpdate(.iOS(interfaceOrientations: .portrait))
            }
        }
    }

    static func allow(_ m: UIInterfaceOrientationMask) {
        guard m != mask else { return }
        mask = m
        for scene in UIApplication.shared.connectedScenes.compactMap({ $0 as? UIWindowScene }) {
            noteChange(in: scene)
            // Back to portrait-only: a phone lying on its side turns
            // upright now rather than on its next move. Not a free window:
            // an open Duo stays the way it is held.
            if m == .portrait, !isFree(scene) {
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

    /// Whether the window is wider than tall right now, read from the
    /// scene's bounds rather than a size class a view may still hold from
    /// before the turn (or an orientation, which an iPhone Duo's inner
    /// display, landscape by nature, does not report as the shape).
    static var isSideways: Bool {
        guard let b = UIApplication.shared.connectedScenes.compactMap({ ($0 as? UIWindowScene)?.windows.first?.bounds }).first else { return false }
        return b.width > b.height
    }

    /// Turn the interface now, whatever the phone's rotation lock says: the
    /// rotate button on the Mac screen, and screenshot runs on a simulator
    /// nobody rotates.
    static func request(_ m: UIInterfaceOrientationMask) {
        for scene in UIApplication.shared.connectedScenes.compactMap({ $0 as? UIWindowScene }) where !isFree(scene) {
            noteChange(in: scene)
            scene.requestGeometryUpdate(.iOS(interfaceOrientations: m)) { err in
                NSLog("[OrientationLock] request failed: %@", err.localizedDescription)
            }
        }
    }
}

/// The app's window, for code that sizes things outside a view's layout.
/// Not `UIScreen.main`: an iPhone Duo has two displays, and the window is
/// on whichever one is in use.
@MainActor
enum AppWindow {
    static var current: UIWindow? {
        let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
        return scenes.lazy.compactMap(\.keyWindow).first ?? scenes.lazy.compactMap(\.windows.first).first
    }
    static var size: CGSize { current?.bounds.size ?? CGSize(width: 393, height: 852) }
    static var scale: CGFloat { current?.traitCollection.displayScale ?? 3 }
}
