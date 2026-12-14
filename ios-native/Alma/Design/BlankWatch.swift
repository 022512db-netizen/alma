import SwiftUI
import UIKit

/// Watches a conversation's lazy stack for the one state it must never rest
/// in: rows in the model and none of them on screen.
///
/// A SwiftUI `LazyVStack` in a `ScrollView` can come out of a resize (the
/// keyboard coming up or going down, the band over the composer growing, a
/// return to the app) with no row realized in the reading area: a blank page
/// that stays blank until a finger scrolls it or the keyboard moves again,
/// since only a scroll or a resize makes the stack look at the offset again
/// ("有些情况下还是会突然看不到消息列表，需要关一下键盘或者滑动一下才能够看到").
/// Each row says when it comes on screen and when it leaves (iOS 18+); with
/// none left, once the page has settled, the watch does what the reader's
/// finger did: it moves the scroll view by a point and back, so the stack
/// lays out at the offset it is really at. Should that not bring a row on
/// screen, the page is rebuilt (a new scroll view identity),
/// which lays everything out again from the bottom anchor. The rebuild is
/// rate-limited in time, never capped for the page's life: a chat open for
/// an hour can go blank more than twice.
///
/// Kept out of view state: rows coming and going while scrolling must not
/// redraw the page.
@MainActor
final class BlankWatch {
    /// Rows showing any sliver on screen (from `onRowShown`).
    private(set) var shown: Set<String> = []
    /// Rows reported visible by `onVisibleRows` (`scrollTargetLayout`).
    private(set) var visibleTargets: Set<String> = []
    /// Last known visible row id, so a rebuild while scrolled up can restore
    /// the reader's position instead of jumping to the bottom (Discord: jujuxia).
    private(set) var lastAnchorID: String?
    /// Whether either visibility hook reports at least one row on screen.
    var anyShown: Bool { !shown.isEmpty || !visibleTargets.isEmpty }
    /// The page is in sight: appeared and not covered by a pushed page,
    /// whose rows leave the screen without anything having gone wrong.
    var onScreen = false
    /// A finger, a fling or a programmatic scroll is moving the page; it
    /// realizes rows of its own, so nothing is judged under it.
    var scrolling = false
    private weak var scrollView: UIScrollView?
    private var pending: Task<Void, Never>?
    private var rebuiltAt = Date.distantPast
    /// How many times this page was rebuilt, for tests and the log.
    private(set) var rebuilds = 0
    private(set) var nudges = 0
    /// Current scroll-view generation: `.onDisappear` callbacks from a
    /// previous generation torn down during a rebuild are ignored so they
    /// cannot remove the new scroll view's rows from `shown`.
    private(set) var generation = 0
    /// Rebuilds since a row was last on screen. A page that stays blank
    /// through three fresh scroll views has nothing a rebuild can bring
    /// back (rows that draw nothing), and rebuilding it again would only
    /// flash the page every few seconds.
    private var fruitless = 0

    func attach(_ s: UIScrollView) { scrollView = s }

    /// A row's report: on screen by any sliver, or none of it. The last one
    /// leaving asks whether the page went blank.
    func row(_ id: String, shown on: Bool, generation: Int? = nil) {
        if let generation, generation != self.generation { return }
        if on {
            shown.insert(id)
            lastAnchorID = id
            fruitless = 0
        } else if shown.remove(id) != nil, !anyShown {
            check("no row shown")
        }
    }

    /// Resets visibility tracking for a new conversation shown in the same view.
    func reset() {
        cancel()
        generation &+= 1
        shown.removeAll()
        visibleTargets.removeAll()
        lastAnchorID = nil
        fruitless = 0
    }

    /// Target visibility report from `scrollTargetLayout` + `onVisibleRows`.
    func setVisibleTargets(_ ids: [String], generation: Int? = nil) {
        if let generation, generation != self.generation { return }
        visibleTargets = Set(ids)
        if let first = ids.first {
            lastAnchorID = first
            fruitless = 0
        }
    }

    /// Rows the page lays out, set on each pass over it.
    var rows = 0
    /// What the page answers with, set once by the page that owns the
    /// watch: whether the reader follows the end, a scroll to the end
    /// marker (laid out whatever the lazy stack realized), a fresh scroll
    /// view, and a line for the connection log.
    var following: () -> Bool = { false }
    var toEnd: () -> Void = {}
    var rebuild: () -> Void = {}
    var log: (String) -> Void = { _ in }
    #if DEBUG
    /// ALMA_DEV_BLANK_THROW: takes the page's rows out of the stack, and
    /// puts them back.
    var devHide: (Bool) -> Void = { _ in }
    fileprivate var devOffsetWatch: NSKeyValueObservation?
    #endif

    /// Looks at the page once things have settled: after `ms`, and only if
    /// nothing asked again in between (a keyboard's animation resizes the
    /// page on every frame; only its end counts). `restart: false` keeps a
    /// look already waiting, so rows streaming in every few hundred
    /// milliseconds can't put it off for good.
    func check(_ why: String, after ms: Int = 350, restart: Bool = true) {
        guard #available(iOS 18, *) else { return }
        if !restart, pending != nil { return }
        pending?.cancel()
        pending = Task { @MainActor [weak self] in
            try? await Task.sleep(for: .milliseconds(ms))
            guard let self, !Task.isCancelled else { return }
            self.pending = nil
            guard self.blank else { return }
            self.log("page went blank (\(why)) nudges=\(self.nudges) rebuilds=\(self.rebuilds) \(self.describe())")
            // What a finger does: the end marker for a reader at the end,
            // otherwise a point's scroll and back where they are.
            self.nudges += 1
            #if DEBUG
            let nudge = !DevBlank.stuck
            #else
            let nudge = true
            #endif
            if nudge { if self.following() { self.toEnd() } else { self.nudge() } }
            try? await Task.sleep(for: .milliseconds(300))
            guard self.blank else { return }
            guard self.fruitless < 3 else { return }
            guard Date().timeIntervalSince(self.rebuiltAt) > 3 else {
                // Too soon after the last rebuild: look again once it may.
                self.check(why, after: 3000)
                return
            }
            self.rebuiltAt = Date()
            self.rebuilds += 1
            self.fruitless += 1
            self.generation &+= 1
            self.shown.removeAll()
            self.visibleTargets.removeAll()
            self.log("rows still off screen (\(why)) \(self.describe()); rebuilding the page (\(self.rebuilds))")
            #if DEBUG
            self.devRebuilt()
            #endif
            self.rebuild()
            // The fresh page may come up blank too: look once more.
            self.check("after rebuild", after: 800)
        }
    }

    func cancel() {
        pending?.cancel()
        pending = nil
    }

    private var blank: Bool {
        #if DEBUG
        if DevBlank.watchOff { return false }
        #endif
        return onScreen && !scrolling && !anyShown && rows > 0 && readable
            && UIApplication.shared.applicationState == .active
    }

    /// There is room to read in: the keyboard and a tall composer together
    /// can cover the whole page, and then no row is on screen with nothing
    /// wrong.
    private var readable: Bool {
        guard let s = scrollView else { return true }
        return s.bounds.height - s.adjustedContentInset.top - s.adjustedContentInset.bottom >= 44
    }

    /// A point down and back up, clamped to the scrollable range: the scroll
    /// view reports both moves, and the stack lays out at the true offset.
    /// An offset past either end (rows that shrank under it) is pulled back
    /// into the range, which is where a reader's bounce would leave it.
    private func nudge() {
        guard let s = scrollView else { return }
        let top = -s.adjustedContentInset.top
        let bottom = max(top, s.contentSize.height + s.adjustedContentInset.bottom - s.bounds.height)
        let y = min(max(s.contentOffset.y, top), bottom)
        let step: CGFloat = y + 1 <= bottom ? 1 : -1
        s.setContentOffset(CGPoint(x: s.contentOffset.x, y: y + step), animated: false)
        s.setContentOffset(CGPoint(x: s.contentOffset.x, y: y), animated: false)
        s.layoutIfNeeded()
    }

    fileprivate func describe() -> String {
        guard let s = scrollView else { return "no scroll view" }
        return "offset=\(Int(s.contentOffset.y)) content=\(Int(s.contentSize.height)) bounds=\(Int(s.bounds.height)) insets=\(Int(s.adjustedContentInset.top))/\(Int(s.adjustedContentInset.bottom))"
    }
}

#if DEBUG
/// Simulator stand-ins for the blank page a phone's keyboard leaves, which
/// the simulator never shows by itself (a following page is pinned back to
/// its end within a frame, whatever its offset):
/// - ALMA_DEV_BLANK_THROW=1: once the keyboard has come up or gone down,
///   the stack realizes no row (they are taken out of it), and stays so
///   until the page's offset moves or the page is rebuilt, which is what
///   the phone showed: the rail, the chips, the composer, and no rows until
///   a finger moved the page.
/// - ALMA_DEV_BLANK_STUCK=1: the nudge does nothing and moving the offset
///   brings nothing back, so only the rebuild can.
/// - ALMA_DEV_BLANK_WATCH_OFF=1: no watch at all, the control.
enum DevBlank {
    static let env = ProcessInfo.processInfo.environment
    static let throwOff = env["ALMA_DEV_BLANK_THROW"] == "1"
    static let stuck = env["ALMA_DEV_BLANK_STUCK"] == "1"
    static let watchOff = env["ALMA_DEV_BLANK_WATCH_OFF"] == "1"
}

extension BlankWatch {
    /// ALMA_DEV_BLANK_THROW, once the keyboard has settled.
    func devThrow() {
        guard DevBlank.throwOff else { return }
        Task { @MainActor [weak self] in
            try? await Task.sleep(for: .milliseconds(1100))
            guard let self, let s = self.scrollView else { return }
            self.devHide(true)
            // The stack shrinking to nothing moves the offset by itself;
            // only a move after that counts.
            try? await Task.sleep(for: .milliseconds(150))
            let at = s.contentOffset.y
            Log.view.error("BLANKDEV rows taken out: \(self.describe())")
            guard !DevBlank.stuck else { return }
            self.devOffsetWatch = s.observe(\.contentOffset) { [weak self] s, _ in
                MainActor.assumeIsolated {
                    guard let self, abs(s.contentOffset.y - at) >= 0.5 else { return }
                    self.devOffsetWatch = nil
                    Log.view.error("BLANKDEV offset moved, rows back: \(self.describe())")
                    self.devHide(false)
                }
            }
        }
    }

    /// The page was rebuilt: a fresh stack realizes its rows.
    func devRebuilt() {
        devOffsetWatch = nil
        devHide(false)
    }
}
#endif
