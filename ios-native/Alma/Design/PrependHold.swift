import SwiftUI
import UIKit

/// Keeps what the reader is looking at in place while rows land above it.
///
/// The reference is the top of the latest page (`holdsPlace(_:)`): rows
/// from "Load earlier" only ever land above it. While held, whenever its
/// place in the content moves (the page landing, then the lazy stack
/// measuring rows above over later passes), the offset moves by the same
/// amount, so on screen it stays where it was. Scrolling doesn't move it in
/// the content, and rows streaming in at the end or changing below it
/// don't either, so none of that counts. Its place is read from a UIKit
/// view where UIKit has put it, and corrected from inside the layout pass
/// that moved it (or changed the content size), so no frame shows the rows
/// pushed down. SwiftUI's geometry reports can't do this: they arrive
/// before or after the new size, sometimes in parts. The hold lasts until
/// the reader drags or the chat goes back to following its end.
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
    private weak var marker: UIView?
    private var sizeWatch: NSKeyValueObservation?
    /// Where the reference was in the content when last in step with the
    /// reading area.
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

    fileprivate func mark(_ v: UIView) {
        marker = v
    }

    func hold() {
        held = place()
    }

    func end() {
        held = nil
    }

    /// The reference's top in the content, where UIKit has it now.
    private func place() -> CGFloat? {
        guard let s = scrollView, let m = marker, m.window != nil, m.isDescendant(of: s) else { return nil }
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
    /// Marks the view `hold` keeps in place: the first thing below where
    /// rows land.
    func holdsPlace(_ hold: PrependHold) -> some View {
        background(alignment: .top) { HoldMarker(hold: hold).frame(height: 1) }
    }
}

/// A UIKit view at the reference's top: where UIKit puts it is where it's
/// drawn, whenever SwiftUI gets round to reporting it.
private struct HoldMarker: UIViewRepresentable {
    let hold: PrependHold

    func makeUIView(context: Context) -> Marker {
        let v = Marker()
        v.isUserInteractionEnabled = false
        v.hold = hold
        hold.mark(v)
        return v
    }

    func updateUIView(_ v: Marker, context: Context) {
        v.hold = hold
        hold.mark(v)
    }

    /// SwiftUI moves whichever view holds it, not necessarily the marker:
    /// every layer from here to the scroll view is watched.
    final class Marker: UIView {
        weak var hold: PrependHold?
        private var watches: [NSKeyValueObservation] = []

        override func didMoveToWindow() {
            super.didMoveToWindow()
            watches = []
            guard window != nil else { return }
            var v: UIView? = self
            while let view = v, !(view is UIScrollView) {
                watches.append(view.layer.observe(\.position) { [weak self] _, _ in self?.moved() })
                watches.append(view.layer.observe(\.bounds) { [weak self] _, _ in self?.moved() })
                v = view.superview
            }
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
