// What a tap opens, made ready while the finger is still on the glass: a
// tap rests 60–120 ms before it lifts, long enough to have a chat's kept
// copy read and the Mac asked for what is new (postmortem/487).

import SwiftUI
import UIKit

extension View {
    /// Runs `ready` once a finger has rested on this row for a moment. One
    /// that sets off to scroll, lands on a list still moving or is joined
    /// by a second asks for nothing. It only watches: taps, swipes, holds
    /// and scrolls go on as they would. iOS 17 has no way to watch without
    /// taking part, and does without.
    @ViewBuilder
    func beforeTap(_ ready: @escaping @MainActor () -> Void) -> some View {
        if #available(iOS 18.0, *) {
            contentShape(Rectangle()).gesture(BeforeTap(ready: ready))
        } else {
            self
        }
    }
}

@available(iOS 18.0, *)
private struct BeforeTap: UIGestureRecognizerRepresentable {
    let ready: @MainActor () -> Void

    func makeCoordinator(converter: CoordinateSpaceConverter) -> Coordinator { Coordinator() }

    func makeUIGestureRecognizer(context: Context) -> RestRecognizer {
        let r = RestRecognizer()
        r.delegate = context.coordinator
        r.ready = ready
        return r
    }

    func updateUIGestureRecognizer(_ r: RestRecognizer, context: Context) { r.ready = ready }

    final class Coordinator: NSObject, UIGestureRecognizerDelegate {
        func gestureRecognizer(_ g: UIGestureRecognizer, shouldRecognizeSimultaneouslyWith other: UIGestureRecognizer) -> Bool { true }
    }
}

/// Never recognizes, so it can neither win a touch nor hold one up.
final class RestRecognizer: UIGestureRecognizer {
    /// Longer than a flick stays within `slop` of where it landed, shorter
    /// than any tap.
    static let rest: TimeInterval = 0.04
    static let slop: CGFloat = 5

    var ready: @MainActor () -> Void = {}
    private var finger: UITouch?
    private var from: CGPoint?
    private var timer: Timer?

    init() {
        super.init(target: nil, action: nil)
        cancelsTouchesInView = false
        delaysTouchesBegan = false
        delaysTouchesEnded = false
    }

    override func canPrevent(_ other: UIGestureRecognizer) -> Bool { false }
    override func canBePrevented(by other: UIGestureRecognizer) -> Bool { false }

    override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent) {
        guard finger == nil, touches.count == 1, let touch = touches.first, !Self.listMoves(over: view) else { return quit() }
        finger = touch
        from = touch.location(in: nil)
        // In the common modes: the run loop is tracking while a finger is down.
        let t = Timer(timeInterval: Self.rest, repeats: false) { [weak self] _ in
            MainActor.assumeIsolated { self?.rested() }
        }
        RunLoop.main.add(t, forMode: .common)
        timer = t
    }

    override func touchesMoved(_ touches: Set<UITouch>, with event: UIEvent) {
        guard let from, let touch = touches.first else { return }
        let to = touch.location(in: nil)
        if hypot(to.x - from.x, to.y - from.y) > Self.slop { quit() }
    }

    // A tap quicker than the rest is a tap all the same.
    override func touchesEnded(_ touches: Set<UITouch>, with event: UIEvent) { rested(); quit() }
    override func touchesCancelled(_ touches: Set<UITouch>, with event: UIEvent) { quit() }
    override func reset() { stop(); finger = nil }

    private func rested() {
        guard from != nil else { return }
        stop()
        ready()
    }

    private func quit() { stop(); state = .failed }

    private func stop() {
        from = nil
        timer?.invalidate()
        timer = nil
    }

    /// A touch on a list still gliding stops it; it opens nothing.
    private static func listMoves(over view: UIView?) -> Bool {
        var v = view
        while let u = v {
            if let s = u as? UIScrollView, s.isDecelerating || s.isDragging { return true }
            v = u.superview
        }
        return false
    }
}
