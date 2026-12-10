import SwiftUI
import UIKit

/// A phone's search field under the band over a list (the chats' and
/// herdr's), scrolled away from with the rows, under the finger, the way a
/// system search bar goes (X: @Alex540545947, "向上滑动搜索框会消失卡顿").
///
/// The field is not in the band. It hangs over the top of the list, at the
/// band's foot, opaque behind it, and the list keeps room for it at its top
/// (`makeRoom`). Scrolled up, it slides up under the band as far as the rows
/// have moved, so it reads as one more row going (`SearchFieldSlot`; only
/// that view redraws as it slides). Once it is all the way under, it goes
/// and the room with it, the rows staying under the finger.
///
/// The room is the scroll view's own top content inset, not a SwiftUI
/// content margin: an inset changes where the list can scroll to and
/// nothing on screen, where a margin relays the rows out over two passes
/// (offset first, then the layout), one frame of them a field's height
/// off. It is changed before the update that shows or hides the field,
/// with no layout pending: a collection view that lays out after an inset
/// change keeps its rows where they were against the old one.
///
/// It was in the band, and went with an animation: the band's foot slid up
/// over ~0.4s while the finger held the rows, and every row ran ~42pt
/// ahead of the finger and back, the reported lurch.
@Observable @MainActor
final class BandCollapse {
    /// How far the field has gone up under the band: 0 … `room`.
    private(set) var covered: CGFloat = 0
    let room: CGFloat
    @ObservationIgnored weak var scrollView: UIScrollView? {
        didSet { if let s = scrollView, s !== oldValue { apply(to: s) } }
    }
    @ObservationIgnored private var roomMade = false

    init(room: CGFloat) {
        self.room = room
    }

    /// The rows are `d` from where they rest under the field (negative:
    /// up). True once the field is all the way under the band.
    func follow(_ d: CGFloat) -> Bool {
        let c = min(max(-d, 0), room)
        if c != covered { covered = c }
        return c >= room
    }

    func reset() {
        if covered != 0 { covered = 0 }
    }

    /// The list keeps room for the field at its top, or not.
    func makeRoom(_ on: Bool) {
        roomMade = on
        guard let s = scrollView else { return }
        apply(to: s)
    }

    private func apply(to s: UIScrollView) {
        let want: CGFloat = roomMade ? room : 0
        guard s.contentInset.top != want else { return }
        // A layout pending from before (a row resized, the list updated)
        // has pinned the rows against the old inset, and would put them
        // back against the new one, the field's height off: it is done
        // first.
        s.layoutIfNeeded()
        let atTop = s.contentOffset.y <= -s.adjustedContentInset.top + 0.5
        // Under a finger, or still going, the rows stay where they are:
        // the room is given or taken where the list can scroll to (pulled
        // down past the top, as when the field is shown, the scroll view
        // keeps them as far past the new top, so they make room for it).
        // At rest (shown or put away by a tap) the list moves with it, at
        // the top when it was there.
        guard !s.isDragging, !s.isDecelerating else {
            s.contentInset.top = want
            return
        }
        UIView.animate(withDuration: 0.25, delay: 0, usingSpringWithDamping: 1, initialSpringVelocity: 0,
                       options: [.allowUserInteraction, .beginFromCurrentState]) {
            s.contentInset.top = want
            let top = -s.adjustedContentInset.top
            if atTop || s.contentOffset.y < top { s.contentOffset.y = top }
        }
    }

    /// Part way under when the list comes to rest: the list scrolls on to
    /// show it whole or put it away, as a system search bar settles.
    func settle() {
        guard covered > 0, covered < room, let s = scrollView, !s.isDragging, !s.isDecelerating else { return }
        let by = covered > room / 2 ? room - covered : -covered
        s.setContentOffset(CGPoint(x: s.contentOffset.x, y: s.contentOffset.y + by), animated: true)
    }
}

/// The search field over the top of the list, at the band's foot (an
/// overlay on the list, which keeps to the band's safe area), going up
/// under the band as far as the rows have.
struct SearchFieldSlot<Field: View>: View {
    let collapse: BandCollapse
    let fill: Color
    @ViewBuilder let field: () -> Field

    var body: some View {
        let c = collapse.covered
        field()
            .opacity(1 - c / collapse.room)
            .frame(maxWidth: .infinity)
            .frame(height: collapse.room, alignment: .top)
            .background(fill)
            .offset(y: -c)
    }
}

/// The scroll view of the list this is behind (`.background` on a List
/// that has no row sure to be there for a `ScrollViewFinder`): the nearest
/// one, around this view, as wide as it and over its middle.
struct ListScrollViewFinder: UIViewRepresentable {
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
            guard let window, bounds.width > 0 else { return }
            let mine = convert(bounds, to: window)
            var v = superview
            while let s = v {
                var queue: [UIView] = s.subviews
                while !queue.isEmpty {
                    let c = queue.removeFirst()
                    if let list = c as? UICollectionView {
                        let r = list.convert(list.bounds, to: window)
                        if abs(r.width - mine.width) < 1, r.minY <= mine.midY, r.maxY >= mine.midY {
                            found?(list)
                            return
                        }
                        continue
                    }
                    queue.append(contentsOf: c.subviews)
                }
                v = s.superview
            }
        }
    }
}
