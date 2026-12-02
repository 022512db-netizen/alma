import SwiftUI
import UIKit

/// The wake a finger leaves as it slides over the chat: drops fall along its
/// path, and the rings each one sends out bend the text they cross, as if the
/// conversation lay under a thin sheet of water. Only text and bubbles carry
/// it (`sendRippleLeaf()`, the same leaves the send's wave passes through), so
/// no scroller, table or web view ever sits under a layer effect. The finger
/// is read off the scroll view's own pan, never a gesture of ours, so the
/// scroll is exactly as it was. Reduce Motion: none of it.
@Observable
@MainActor
final class TouchRipples {
    struct Drop {
        var at: CGPoint
        var born: Float
        var strength: Float
    }

    /// Live drops, oldest first, and the clock they run on.
    struct State {
        var drops: [Drop] = []
        var time: Float = 0
        var packed: [Float] { drops.flatMap { [Float($0.at.x), Float($0.at.y), $0.born, $0.strength] } }
    }

    private(set) var state = State()

    // Keep in step with TouchRipple.metal.
    static let life: Float = 1.5
    static let maxShift: CGFloat = 5
    /// The finger's travel between two drops: closer and the rings merge
    /// into a smear, further and the wake breaks into separate splashes.
    static let spacing: CGFloat = 34
    static let maxDrops = 10

    @ObservationIgnored private var link: CADisplayLink?
    @ObservationIgnored private var lastDrop: CGPoint?
    @ObservationIgnored private let epoch = CACurrentMediaTime()

    private var now: Float { Float(CACurrentMediaTime() - epoch) }

    /// One step of the scroll view's pan, in window space.
    func track(_ pan: UIPanGestureRecognizer) {
        let at = pan.location(in: nil)
        switch pan.state {
        case .began:
            lastDrop = at
            drop(at, strength: 0.55)
        case .changed:
            guard let last = lastDrop, hypot(at.x - last.x, at.y - last.y) >= Self.spacing else { return }
            lastDrop = at
            let v = pan.velocity(in: nil)
            // A slow, deliberate drag leaves soft rings; a quick swipe a
            // livelier wake, never more than a full drop.
            drop(at, strength: Float(min(1, max(0.35, hypot(v.x, v.y) / 1600))))
        default:
            lastDrop = nil
        }
    }

    #if DEBUG
    /// `ALMA_DEV_TOUCH_RIPPLE=<seconds>`: a full drop at `at` on that beat,
    /// to film the rings on a still page.
    func devDrop(_ at: CGPoint) { drop(at, strength: 1) }
    #endif

    private func drop(_ at: CGPoint, strength: Float) {
        var s = state
        s.time = now
        s.drops.removeAll { s.time - $0.born >= Self.life }
        s.drops.append(Drop(at: at, born: s.time, strength: strength))
        if s.drops.count > Self.maxDrops { s.drops.removeFirst(s.drops.count - Self.maxDrops) }
        state = s
        startClock()
    }

    private func startClock() {
        guard link == nil else { return }
        let l = CADisplayLink(target: Tick(self), selector: #selector(Tick.fire))
        l.preferredFrameRateRange = CAFrameRateRange(minimum: 60, maximum: 120, preferred: 120)
        l.add(to: .main, forMode: .common)
        link = l
    }

    fileprivate func tick() {
        var s = state
        s.time = now
        s.drops.removeAll { s.time - $0.born >= Self.life }
        if s.drops.isEmpty {
            link?.invalidate()
            link = nil
        }
        state = s
    }

    /// CADisplayLink holds its target strongly; this holds the ripples
    /// weakly. The link runs on the main run loop.
    @MainActor
    private final class Tick: NSObject {
        weak var owner: TouchRipples?
        init(_ owner: TouchRipples) { self.owner = owner }
        @objc func fire() { owner?.tick() }
    }
}

extension EnvironmentValues {
    @Entry var touchRipples: TouchRipples? = nil
}

extension View {
    /// The chat's scroll view: a finger sliding over it leaves a wake in its
    /// text. Pair with `TouchRippleProbe()` inside the scroll content.
    func touchRippleHost(_ ripples: TouchRipples) -> some View {
        environment(\.touchRipples, ripples)
    }
}

/// Text the finger's wake bends (applied by `sendRippleLeaf()`).
struct TouchRippleLeaf: ViewModifier {
    @Environment(\.touchRipples) private var ripples

    func body(content: Content) -> some View {
        // Read here, so only the leaves redraw on each tick, never the chat.
        let state = ripples?.state ?? TouchRipples.State()
        let drops = state.packed
        let time = state.time
        content.visualEffect { line, proxy in
            let frame = proxy.frame(in: .global)
            // Past a GPU texture's side the text would draw blank.
            let on = !drops.isEmpty && frame.height < 4000
            return line.layerEffect(
                ShaderLibrary.touchRipple(.float2(frame.minX, frame.minY), .float(time), .floatArray(drops)),
                maxSampleOffset: CGSize(width: TouchRipples.maxShift, height: TouchRipples.maxShift),
                isEnabled: on)
        }
    }
}

/// Sits inside the scroll content and listens to the scroll view's own pan
/// (an extra target on it: nothing to win or lose against the scroll).
struct TouchRippleProbe: View {
    @Environment(\.touchRipples) private var ripples
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        if let ripples, !reduceMotion {
            Probe(ripples: ripples)
                .frame(width: 0, height: 0)
                .allowsHitTesting(false)
                .accessibilityHidden(true)
        }
    }

    private struct Probe: UIViewRepresentable {
        let ripples: TouchRipples
        func makeUIView(context: Context) -> ProbeView {
            let v = ProbeView()
            v.isUserInteractionEnabled = false
            v.ripples = ripples
            return v
        }
        func updateUIView(_ v: ProbeView, context: Context) { v.ripples = ripples }
        static func dismantleUIView(_ v: ProbeView, coordinator: ()) { v.detach() }
    }

    final class ProbeView: UIView {
        weak var ripples: TouchRipples?
        private weak var pan: UIPanGestureRecognizer?

        override func didMoveToWindow() {
            super.didMoveToWindow()
            detach()
            attach()
        }

        // As ScrollViewFinder: the scroll view may only be above it by the
        // time it is laid out.
        override func layoutSubviews() {
            super.layoutSubviews()
            if pan == nil { attach() }
        }

        private func attach() {
            guard window != nil else { return }
            var v = superview
            while let s = v, !(s is UIScrollView) { v = s.superview }
            guard let scroll = v as? UIScrollView else { return }
            scroll.panGestureRecognizer.addTarget(self, action: #selector(moved(_:)))
            pan = scroll.panGestureRecognizer
            #if DEBUG
            NSLog("TouchRipple: listening to %@", String(describing: type(of: scroll)))
            if dev == nil, let beat = ProcessInfo.processInfo.environment["ALMA_DEV_TOUCH_RIPPLE"].flatMap(Double.init) {
                dev = Timer.scheduledTimer(withTimeInterval: beat, repeats: true) { [weak self] _ in
                    MainActor.assumeIsolated {
                        guard let self, let w = self.window else { return }
                        self.ripples?.devDrop(CGPoint(x: w.bounds.midX, y: w.bounds.midY))
                    }
                }
            }
            #endif
        }

        #if DEBUG
        private var dev: Timer?
        isolated deinit { dev?.invalidate() }
        #endif

        func detach() {
            pan?.removeTarget(self, action: #selector(moved(_:)))
            pan = nil
        }

        @objc private func moved(_ g: UIPanGestureRecognizer) {
            #if DEBUG
            if g.state == .began { NSLog("TouchRipple: pan began") }
            #endif
            ripples?.track(g)
        }
    }
}
