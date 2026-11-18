// A page never stands larger than the window it is on. On an iPhone Duo,
// folding hands the window to the narrow outer display; a view controller's
// view that was off the window at that moment (or missed the move) could
// keep the inner display's size. The page then ran past the screen's right
// edge, under the rail, and its foot (the composer, the working bar) sat
// below the bottom with no way back short of a relaunch.
//
// Whoever notices (RailProbe, on every page with a rail) asks here once the
// current layout pass is over; a controller's view larger than what holds
// it is given its holder's bounds again, and the window lays out anew.

import UIKit

@MainActor
enum WindowFit {
    private static var pending = false

    static func heal(from view: UIView, in window: UIWindow) {
        #if DEBUG
        if ProcessInfo.processInfo.environment["ALMA_DEV_NO_FIT"] != nil { return }
        #endif
        guard oversized(view, in: window) || windowStale(window) else { return }
        guard !pending else { return }
        pending = true
        // After this pass: mid-rotation a view may be larger than its holder
        // for a moment, until the pass reaches it.
        DispatchQueue.main.async { [weak view, weak window] in
            pending = false
            guard let view, let window, view.window === window else { return }
            fix(from: view, in: window)
        }
    }

    /// The view is larger than the window: not where it lies (a page
    /// sliding in starts off to the side), only its size.
    private static func oversized(_ view: UIView, in window: UIWindow) -> Bool {
        let size = view.convert(view.bounds, to: window).size
        return size.width > window.bounds.width + 1 || size.height > window.bounds.height + 1
    }

    private static func windowStale(_ window: UIWindow) -> Bool {
        guard let scene = window.windowScene else { return false }
        let s = scene.coordinateSpace.bounds.size, w = window.bounds.size
        return abs(s.width - w.width) > 1 || abs(s.height - w.height) > 1
    }

    private static func fix(from view: UIView, in window: UIWindow) {
        var fixed: [String] = []
        if windowStale(window), let scene = window.windowScene {
            fixed.append("window \(describe(window.bounds.size)) → \(describe(scene.coordinateSpace.bounds.size))")
            window.frame = scene.coordinateSpace.bounds
        }
        if oversized(view, in: window) {
            // From the window down, so each holder is right before what it holds.
            var chain: [UIView] = []
            var v: UIView? = view
            while let current = v, current !== window { chain.append(current); v = current.superview }
            for current in chain.reversed() {
                guard let holder = current.superview, current.next is UIViewController,
                      !(holder is UIScrollView) else { continue }
                let size = current.bounds.size, room = holder.bounds.size
                guard size.width > room.width + 1 || size.height > room.height + 1 else { continue }
                fixed.append("\(type(of: current.next!)) \(describe(size)) in \(describe(room))")
                current.frame = holder.bounds
                current.setNeedsLayout()
            }
        }
        guard !fixed.isEmpty else { return }
        Log.view.error("window fit (\(describe(window.bounds.size))): " + fixed.joined(separator: "; "))
        window.setNeedsLayout()
        window.layoutIfNeeded()
    }

    private static func describe(_ s: CGSize) -> String { "\(Int(s.width))×\(Int(s.height))" }

    #if DEBUG
    /// ALMA_DEV_STALE_FIT=1: a few seconds in, the window
    /// takes the open Duo's size, as a fold that missed it can leave it.
    static func devStale(from view: UIView) {
        guard ProcessInfo.processInfo.environment["ALMA_DEV_STALE_FIT"] != nil else { return }
        devProbe = view
        guard !devArmed else { return }
        devArmed = true
        DispatchQueue.main.asyncAfter(deadline: .now() + 6) {
            // The window keeps the open Duo's size, as a fold that missed
            // it left it; everything in it lays out to that size.
            guard let window = devProbe?.window else { Log.view.info("dev stale fit: no window"); return }
            Log.view.info("dev stale fit: window → 669×951")
            window.frame = CGRect(origin: .zero, size: CGSize(width: 669, height: 951))
        }
    }
    private static weak var devProbe: UIView?
    private static var devArmed = false
    #endif
}
