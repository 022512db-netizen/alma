import SwiftUI
import UIKit

/// The wake a finger leaves as it slides over the chat: the page lies under a
/// thin sheet of water, and the finger drags through it. Every few points of
/// its path sends out a ring; swept from point to point the rings make a V
/// behind the finger, its arms carrying a few crests that are born at the
/// back and run out to the front, and once the finger lifts the V rounds
/// into rings that spread and settle. A ring rides with the finger itself,
/// leaning the way it goes, so the water answers where the finger is, not
/// where it was. It is all worked out per point on the GPU from the path
/// (`TouchRipple.metal`), and shows twice: the text under it bends with the
/// swell of the wake, little with each crest (`TouchRippleLeaf`, on the same
/// text and bubble leaves the send's wave passes through, so no scroller,
/// table or web view ever sits under a layer effect), and the crests shade
/// the page faintly (`TouchRippleSurface`). The finger is read off the
/// scroll view's own pan, never a gesture of ours, so the scroll is exactly
/// as it was. Reduce Motion: none of it.
@Observable
@MainActor
final class TouchRipples {
    /// The water as the shaders read it, in global points.
    struct State {
        /// x, y, ring radius, strength per point of the path; the strength
        /// is stored as -1 - strength where a new stroke starts.
        var wake: [Float] = [0, 0, 0, -1]
        /// The wake's bounds: min x, min y, max x, max y.
        var box = SIMD4<Float>(1, 1, 0, 0)
        /// The finger: x, y, strength of the ring riding with it.
        var head = SIMD4<Float>(0, 0, 0, 0)
        /// Which way, and how much, that ring leans.
        var heading = SIMD2<Float>(0, 0)
        var moving = false
    }

    private(set) var state = State()

    // Keep in step with TouchRipple.metal and TouchRipple.kt.
    nonisolated static let maxShift: CGFloat = 3
    /// pt between crests.
    static let wave: Float = 14
    /// s a point of the path lasts.
    static let life: Float = 1.1
    /// How fast a ring dies away, per second.
    static let decay: Float = 2.2
    /// The finger's ring: radius and width, pt.
    static let collar: Float = 26
    static let collarWidth: Float = 7
    /// A new point of the path once the finger has gone this far (pt) and
    /// this long (s) since the last.
    static let spacing: CGFloat = 12
    static let interval: CFTimeInterval = 1.0 / 40
    /// s the finger's ring leads the pan by, to land where the finger is
    /// when the frame shows.
    static let lead: CGFloat = 0.012
    static let maxPoints = 48

    private struct Point {
        var at: CGPoint
        var born: CFTimeInterval
        /// pt/s its ring spreads: a third of the finger's speed, which
        /// opens the V to the angle of a real wake.
        var spread: Float
        var strength: Float
        var linked: Bool
    }

    @ObservationIgnored private var path: [Point] = []
    @ObservationIgnored private var finger: CGPoint?
    @ObservationIgnored private var velocity = CGPoint.zero
    @ObservationIgnored private var collarStrength: Float = 0
    @ObservationIgnored private var link: CADisplayLink?
    @ObservationIgnored private var lastTick: CFTimeInterval = 0
    #if DEBUG
    @ObservationIgnored private var stroke: (from: CGPoint, to: CGPoint, at: CFTimeInterval)?
    #endif

    /// One step of the scroll view's pan, in window space.
    func track(_ pan: UIPanGestureRecognizer) {
        let at = pan.location(in: nil)
        switch pan.state {
        case .began:
            down(at)
        case .changed:
            move(at, velocity: pan.velocity(in: nil))
        default:
            up(at)
        }
    }

    #if DEBUG
    /// `ALMA_DEV_TOUCH_RIPPLE=<seconds>`: a finger sliding across the middle
    /// of the window on that beat, to film the wake on a still page.
    func devStroke(across bounds: CGRect) {
        let y = bounds.minY + bounds.height * 0.42
        stroke = (CGPoint(x: bounds.width * 0.12, y: y), CGPoint(x: bounds.width * 0.88, y: y), CACurrentMediaTime())
        down(CGPoint(x: bounds.width * 0.12, y: y))
    }
    #endif

    private func down(_ at: CGPoint) {
        finger = at
        velocity = .zero
        // The touch itself: a small ring where the finger went in.
        path.append(Point(at: at, born: CACurrentMediaTime(), spread: 60, strength: 0.4, linked: false))
        trim()
        wake()
        publish()
    }

    private func move(_ at: CGPoint, velocity v: CGPoint) {
        guard finger != nil else { return down(at) }
        finger = at
        velocity = v
        let now = CACurrentMediaTime()
        if let last = path.last, now - last.born >= Self.interval {
            let gone = hypot(at.x - last.at.x, at.y - last.at.y)
            if gone >= Self.spacing {
                path.append(point(at, now, speed: Float(gone / (now - last.born)), linked: true))
                trim()
            }
        }
        wake()
        publish()
    }

    private func up(_ at: CGPoint) {
        guard finger != nil else { return }
        // Where the finger left the water, so the V closes there and rounds out.
        let now = CACurrentMediaTime()
        let speed = path.last.map { Float(hypot(at.x - $0.at.x, at.y - $0.at.y) / max(0.008, now - $0.born)) }
        path.append(point(at, now, speed: speed ?? 0, linked: !path.isEmpty))
        trim()
        finger = nil
        publish()
    }

    /// A point of the path, its ring as strong and as quick as the finger
    /// was getting there (`speed`, pt/s).
    private func point(_ at: CGPoint, _ now: CFTimeInterval, speed: Float, linked: Bool) -> Point {
        return Point(at: at, born: now, spread: min(500, max(40, speed / 3)),
                     strength: Self.strength(speed), linked: linked)
    }

    /// How high a ring stands for a finger this fast (pt/s).
    private static func strength(_ speed: Float) -> Float {
        pow(min(1, speed / 700), 0.6)
    }

    private func trim() {
        if path.count > Self.maxPoints { path.removeFirst(path.count - Self.maxPoints) }
        if let first = path.first, first.linked { path[0].linked = false }
    }

    private func wake() {
        guard link == nil else { return }
        lastTick = CACurrentMediaTime()
        let l = CADisplayLink(target: Tick(self), selector: #selector(Tick.fire))
        l.preferredFrameRateRange = CAFrameRateRange(minimum: 60, maximum: 120, preferred: 120)
        l.add(to: .main, forMode: .common)
        link = l
    }

    fileprivate func tick() {
        let now = CACurrentMediaTime()
        #if DEBUG
        if let s = stroke {
            let t = CGFloat(now - s.at) * 500 / max(1, s.to.x - s.from.x)
            let at = CGPoint(x: s.from.x + (s.to.x - s.from.x) * min(1, t), y: s.from.y)
            if t >= 1 {
                stroke = nil
                up(at)
            } else {
                move(at, velocity: CGPoint(x: 500, y: 0))
            }
        }
        #endif
        // The finger's ring comes in quickly and leaves a little slower.
        let dt = Float(min(0.05, now - lastTick))
        lastTick = now
        let speed = Float(hypot(velocity.x, velocity.y))
        let target: Float = finger == nil ? 0 : 0.25 + 0.75 * min(1, speed / 600)
        let rate: Float = target > collarStrength ? 12 : 7
        collarStrength += (target - collarStrength) * (1 - exp(-rate * dt))
        path.removeAll { Float(now - $0.born) >= Self.life }
        trim()
        if finger == nil && path.isEmpty && collarStrength < 0.01 {
            calm()
        } else {
            publish()
        }
    }

    private func publish() {
        let now = CACurrentMediaTime()
        var wake: [Float] = []
        wake.reserveCapacity((path.count + 1) * 4)
        var lo = SIMD2<Float>(repeating: .greatestFiniteMagnitude)
        var hi = SIMD2<Float>(repeating: -.greatestFiniteMagnitude)
        func add(_ at: CGPoint, _ r: Float, _ a: Float, _ linked: Bool) {
            let p = SIMD2<Float>(Float(at.x), Float(at.y))
            wake += [p.x, p.y, r, linked ? a : -1 - a]
            let reach = r + 2 * Self.wave + 1
            lo = pointwiseMin(lo, p - reach)
            hi = pointwiseMax(hi, p + reach)
        }
        for p in path {
            let age = Float(now - p.born)
            let r = p.spread * max(0, age)
            let fade = 1 - smoothstep(Self.life * 0.6, Self.life, age)
            let a = p.strength * exp(-Self.decay * max(0, age)) / (1 + r / 30).squareRoot() * fade
            add(p.at, r, a, p.linked)
        }
        var head = SIMD4<Float>(0, 0, 0, 0)
        var heading = SIMD2<Float>(0, 0)
        if let f = finger {
            // Where the finger will be when this frame shows.
            var lead = CGPoint(x: velocity.x * Self.lead, y: velocity.y * Self.lead)
            let l = hypot(lead.x, lead.y)
            if l > 24 { lead = CGPoint(x: lead.x * 24 / l, y: lead.y * 24 / l) }
            let at = CGPoint(x: f.x + lead.x, y: f.y + lead.y)
            let speed = Float(hypot(velocity.x, velocity.y))
            add(at, 0, Self.strength(speed), !path.isEmpty)
            head = SIMD4<Float>(Float(at.x), Float(at.y), collarStrength, 0)
            if speed > 1 {
                let lean = 0.6 * min(1, speed / 800) / speed
                heading = SIMD2<Float>(Float(velocity.x) * lean, Float(velocity.y) * lean)
            }
        } else if collarStrength > 0.01, let last = path.last {
            head = SIMD4<Float>(Float(last.at.x), Float(last.at.y), collarStrength, 0)
        }
        if head.z > 0 {
            let p = SIMD2<Float>(head.x, head.y)
            let reach = Self.collar + 3 * Self.collarWidth + 1
            lo = pointwiseMin(lo, p - reach)
            hi = pointwiseMax(hi, p + reach)
        }
        if wake.isEmpty { wake = [0, 0, 0, -1] }
        state = State(wake: wake, box: SIMD4<Float>(lo.x, lo.y, hi.x, hi.y), head: head, heading: heading,
                      moving: true)
    }

    private func smoothstep(_ a: Float, _ b: Float, _ x: Float) -> Float {
        let t = min(1, max(0, (x - a) / (b - a)))
        return t * t * (3 - 2 * t)
    }

    private func calm() {
        link?.invalidate()
        link = nil
        path.removeAll()
        collarStrength = 0
        if state.moving { state = State() }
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
    /// The chat's scroll view: a finger sliding over it leaves a wake in the
    /// water over its page. Pair with `TouchRippleProbe()` inside the scroll
    /// content.
    func touchRippleHost(_ ripples: TouchRipples) -> some View {
        environment(\.touchRipples, ripples)
            .overlay { TouchRippleSurface(ripples: ripples) }
    }
}

extension TouchRipples.State {
    /// The shader's arguments after `origin`, in TouchRipple.metal's order.
    var arguments: [Shader.Argument] {
        [.floatArray(wake), .float4(box.x, box.y, box.z, box.w), .float4(head.x, head.y, head.z, head.w),
         .float2(heading.x, heading.y)]
    }

    /// Whether the water moves anywhere in `frame` (global points).
    func touches(_ frame: CGRect) -> Bool {
        guard moving else { return false }
        let pad = Float(TouchRipples.maxShift)
        return Float(frame.maxX) >= box.x - pad && Float(frame.minX) <= box.z + pad
            && Float(frame.maxY) >= box.y - pad && Float(frame.minY) <= box.w + pad
    }
}

/// The water's own shade over the page, only while it moves.
private struct TouchRippleSurface: View {
    let ripples: TouchRipples

    var body: some View {
        let state = ripples.state
        if state.moving {
            Rectangle()
                .fill(.white)
                .visualEffect { surface, proxy in
                    let origin = proxy.frame(in: .global).origin
                    return surface.colorEffect(Shader(function: ShaderFunction(library: .default, name: "touchRippleShade"),
                                                      arguments: [.float2(origin)] + state.arguments))
                }
                .allowsHitTesting(false)
                .accessibilityHidden(true)
        }
    }
}

/// Text the finger's wake bends (applied by `sendRippleLeaf()`).
struct TouchRippleLeaf: ViewModifier {
    @Environment(\.touchRipples) private var ripples

    func body(content: Content) -> some View {
        // Read here, so only the leaves redraw on each tick, never the chat.
        let state = ripples?.state ?? TouchRipples.State()
        content.visualEffect { line, proxy in
            let frame = proxy.frame(in: .global)
            // Only text the wake reaches; past a GPU texture's side the text
            // would draw blank.
            let on = state.touches(frame) && frame.height < 4000
            return line.layerEffect(
                Shader(function: ShaderFunction(library: .default, name: "touchRipple"),
                       arguments: [.float2(frame.origin)] + state.arguments),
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
    @AppStorage(ChatWater.key) private var water = ChatWater.defaultOn

    var body: some View {
        if let ripples, !reduceMotion, water {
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
                        self.ripples?.devStroke(across: w.bounds)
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
