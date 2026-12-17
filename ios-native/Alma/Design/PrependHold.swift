import SwiftUI
import UIKit

/// Keeps what the reader is looking at in place while rows land above it.
///
/// The reference is a mounted view below where rows from "Load earlier"
/// land (`holdsPlace(_:)`): the primary view when one is marked, or the
/// mounted row nearest the top of the reading area inside the lazy stack.
/// While held, whenever its place in the content moves (the page landing, then the lazy stack
/// measuring rows above over later passes), the offset moves by the same
/// amount, so on screen it stays where it was. Scrolling doesn't move it in
/// the content, and rows streaming in at the end or changing below it
/// don't either, so none of that counts. Its place is read from a UIKit
/// view where UIKit has put it, and corrected from inside the layout pass
/// that moved it (or changed the content size), so no frame shows the rows
/// pushed down. SwiftUI's geometry reports can't do this: they arrive
/// before or after the new size, sometimes in parts. Layer observers attach
/// only to the chosen reference while a hold is active, keeping ordinary
/// scrolling free of per-row KVO work. The hold lasts until the reader
/// drags or the chat goes back to following its end.
///
/// It replaces a SwiftUI hold that measured the part above with
/// `onGeometryChange` into view state and moved there with
/// `ScrollPosition.scrollTo(y:)` a turn later: each move made the lazy
/// stack realize rows at the new offset, which changed the measured height,
/// which moved again, every turn re-evaluating the whole transcript, and the
/// main thread never came back until the watchdog killed the app.
@MainActor
final class PrependHold: NSObject {
    private weak var scrollView: UIScrollView?
    private weak var primaryMarker: HoldMarker.Marker?
    private let markers = NSHashTable<HoldMarker.Marker>.weakObjects()
    private weak var activeMarker: HoldMarker.Marker?
    private var sizeWatch: NSKeyValueObservation?
    /// Where the active reference was in the content when last in step with
    /// the reading area.
    private var held: CGFloat?

    var isHolding: Bool { held != nil }

    #if DEBUG
    override init() {
        super.init()
        NotificationCenter.default.addObserver(self, selector: #selector(stressBegan), name: ScrollStress.began, object: nil)
    }

    /// A scroll benchmark moves the page itself, as a drag: let go.
    @objc private func stressBegan() { end() }
    #endif
    /// How many times a hold moved the offset, for tests.
    private(set) var corrections = 0

    func attach(_ s: UIScrollView) {
        guard s !== scrollView else { return }
        scrollView?.panGestureRecognizer.removeTarget(self, action: #selector(pan(_:)))
        scrollView = s
        s.panGestureRecognizer.addTarget(self, action: #selector(pan(_:)))
        sizeWatch = s.observe(\.contentSize, options: [.new]) { [weak self] _, _ in
            MainActor.assumeIsolated { self?.correct() }
        }
    }

    fileprivate func mark(_ v: HoldMarker.Marker, primary: Bool) {
        if primary { primaryMarker = v }
        if v.window != nil { markers.add(v) }
    }

    fileprivate func register(_ v: HoldMarker.Marker) {
        markers.add(v)
    }

    fileprivate func unregister(_ v: HoldMarker.Marker) {
        markers.remove(v)
    }

    fileprivate func isActive(_ v: HoldMarker.Marker) -> Bool {
        activeMarker === v && held != nil
    }

    func hold() {
        end()
        guard let chosen = pickMarker() else { return }
        activeMarker = chosen.marker
        held = chosen.y
        chosen.marker.startWatching()
    }

    func end() {
        activeMarker?.stopWatching()
        activeMarker = nil
        held = nil
    }

    /// Picks a mounted reference that will stay on screen across the prepend:
    /// first marker in the reading area, else the nearest one just above it
    /// (the top of the live tail or of a tall reply spanning the viewport),
    /// else the nearest one below it.
    private func pickMarker() -> (marker: HoldMarker.Marker, y: CGFloat)? {
        guard let s = scrollView else { return nil }
        var seen = Set<ObjectIdentifier>()
        var candidates: [(marker: HoldMarker.Marker, y: CGFloat)] = []
        let pool = markers.allObjects + (primaryMarker.map { [$0] } ?? [])
        for m in pool {
            guard seen.insert(ObjectIdentifier(m)).inserted,
                  m.window != nil, m.isDescendant(of: s) else { continue }
            candidates.append((m, m.convert(CGPoint.zero, to: s).y))
        }
        guard !candidates.isEmpty else { return nil }
        let top = s.contentOffset.y + s.adjustedContentInset.top
        let bottom = s.contentOffset.y + s.bounds.height - s.adjustedContentInset.bottom
        if let visible = candidates.filter({ $0.y >= top && $0.y <= bottom }).min(by: { $0.y < $1.y }) {
            return visible
        }
        if let above = candidates.filter({ $0.y < top }).max(by: { $0.y < $1.y }) {
            return above
        }
        return candidates.min(by: { $0.y < $1.y })
    }

    /// The active reference's top in the content, where UIKit has it now.
    private func place() -> CGFloat? {
        guard let s = scrollView, let m = activeMarker, m.window != nil, m.isDescendant(of: s) else { return nil }
        return m.convert(CGPoint.zero, to: s).y
    }

    /// Something moved: the content size, or the reference itself. Called
    /// from within the layout pass that moved it, before it's drawn.
    fileprivate func correct() {
        guard let held, let now = place(), let s = scrollView else { return }
        let d = now - held
        guard abs(d) > 0.5 else { return }
        s.contentOffset.y = max(s.contentOffset.y + d, -s.adjustedContentInset.top)
        corrections += 1
        self.held = now
    }

    /// The reader took over.
    @objc private func pan(_ g: UIPanGestureRecognizer) {
        if g.state == .began { end() }
    }
}

extension View {
    /// Marks a view `hold` can keep in place while earlier rows prepend above
    /// it. Pass `primary: false` on individual older rows so a prepend while
    /// the live tail is scrolled off screen still has a mounted anchor.
    func holdsPlace(_ hold: PrependHold, primary: Bool = true, when enabled: Bool = true) -> some View {
        background(alignment: .top) {
            if enabled { HoldMarker(hold: hold, primary: primary).frame(height: 1) }
        }
    }
}

/// A UIKit view at a reference's top: where UIKit puts it is where it's
/// drawn, whenever SwiftUI gets round to reporting it.
fileprivate struct HoldMarker: UIViewRepresentable {
    let hold: PrependHold
    let primary: Bool

    func makeUIView(context: Context) -> Marker {
        let v = Marker()
        v.isUserInteractionEnabled = false
        v.hold = hold
        hold.mark(v, primary: primary)
        return v
    }

    func updateUIView(_ v: Marker, context: Context) {
        v.hold = hold
        hold.mark(v, primary: primary)
    }

    static func dismantleUIView(_ v: Marker, coordinator: ()) {
        v.stopWatching()
        v.hold?.unregister(v)
    }

    /// SwiftUI moves whichever view holds it, not necessarily the marker:
    /// every layer from here to the scroll view is watched while this marker
    /// is the active hold reference.
    final class Marker: UIView {
        weak var hold: PrependHold?
        private var watches: [NSKeyValueObservation] = []

        override func didMoveToWindow() {
            super.didMoveToWindow()
            if window != nil {
                hold?.register(self)
                if hold?.isActive(self) == true { startWatching() }
            } else {
                stopWatching()
                hold?.unregister(self)
            }
        }

        func startWatching() {
            watches = []
            guard window != nil else { return }
            var v: UIView? = self
            while let view = v, !(view is UIScrollView) {
                watches.append(view.layer.observe(\.position) { [weak self] _, _ in self?.moved() })
                watches.append(view.layer.observe(\.bounds) { [weak self] _, _ in self?.moved() })
                v = view.superview
            }
        }

        func stopWatching() {
            watches = []
        }

        private func moved() {
            MainActor.assumeIsolated { hold?.correct() }
        }
    }
}

/// Hands over the UIKit scroll view a SwiftUI `ScrollView` is drawn in.
/// Placed as a background inside the scroll view's content.
struct ScrollViewFinder: UIViewRepresentable {
    let found: (UIScrollView) -> Void

    func makeUIView(context: Context) -> Probe {
        let v = Probe()
        v.found = found
        v.isUserInteractionEnabled = false
        return v
    }

    func updateUIView(_ v: Probe, context: Context) {
        v.found = found
    }

    final class Probe: UIView {
        var found: ((UIScrollView) -> Void)?

        override func didMoveToWindow() {
            super.didMoveToWindow()
            look()
        }

        override func layoutSubviews() {
            super.layoutSubviews()
            look()
        }

        private func look() {
            var v = superview
            while let s = v {
                if let s = s as? UIScrollView {
                    found?(s)
                    return
                }
                v = s.superview
            }
        }
    }
}

/// Locks a horizontal SwiftUI `ScrollView` to sideways scrolling only.
/// Placed as a `.background` inside the scroll view's content (like
/// `ScrollViewFinder`). Strips any inherited `UIRefreshControl` (SwiftUI
/// propagates `.refreshable` even across `fullScreenCover` and forces
/// `alwaysBounceVertical = true`), disables vertical bounce, locks drag
/// direction, and ignores vertical safe-area inset adjustments.
struct HorizontalScrollLock: UIViewRepresentable {
    @MainActor
    static func apply(to scrollView: UIScrollView) {
        if scrollView.refreshControl != nil { scrollView.refreshControl = nil }
        if scrollView.alwaysBounceVertical { scrollView.alwaysBounceVertical = false }
        if #available(iOS 17.4, *), scrollView.bouncesVertically { scrollView.bouncesVertically = false }
        if !scrollView.isDirectionalLockEnabled { scrollView.isDirectionalLockEnabled = true }
        if scrollView.contentInsetAdjustmentBehavior != .never {
            scrollView.contentInsetAdjustmentBehavior = .never
        }
    }

    func makeUIView(context: Context) -> Probe {
        let v = Probe()
        v.isUserInteractionEnabled = false
        return v
    }

    func updateUIView(_ v: Probe, context: Context) {
        v.lock()
    }

    final class Probe: UIView {
        private weak var observed: UIScrollView?
        private var refreshControlObs: NSKeyValueObservation?
        private var alwaysBounceObs: NSKeyValueObservation?

        override func didMoveToWindow() {
            super.didMoveToWindow()
            if window != nil { lock() } else { detach() }
        }

        override func layoutSubviews() {
            super.layoutSubviews()
            lock()
        }

        func lock() {
            var v = superview
            while let s = v {
                if let sv = s as? UIScrollView {
                    attach(sv)
                    HorizontalScrollLock.apply(to: sv)
                    return
                }
                v = s.superview
            }
        }

        private func attach(_ sv: UIScrollView) {
            guard observed !== sv else { return }
            detach()
            observed = sv
            refreshControlObs = sv.observe(\.refreshControl, options: [.new]) { sv, _ in
                MainActor.assumeIsolated { HorizontalScrollLock.apply(to: sv) }
            }
            alwaysBounceObs = sv.observe(\.alwaysBounceVertical, options: [.new]) { sv, _ in
                MainActor.assumeIsolated { HorizontalScrollLock.apply(to: sv) }
            }
        }

        private func detach() {
            refreshControlObs = nil
            alwaysBounceObs = nil
            observed = nil
        }
    }
}
