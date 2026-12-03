import SwiftUI
import UIKit
import UIKit.UIGestureRecognizerSubclass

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
/// as it was.
///
/// A fingertip that touches the page without sliding (a tap, or a hold)
/// dips into still water instead, and the water answers as real water does:
/// the dent springs back and sends out a train of rings, short quick ripples
/// running ahead of longer, slower swells, so the train widens and the
/// middle calms as it goes. That is the exact linear solution for water
/// (gravity and surface tension, damped by viscosity), worked out ahead of
/// time into a table of the surface's slope by distance and age
/// (`TouchRippleTable.bin`); the text bends through each ring, and each
/// ring catches the light on one side and shades on the other. Reduce
/// Motion: none of it.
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
        /// x, y, strength, 0 per touch.
        var drops: [Float] = [0, 0, 0, 0]
        /// The slope of each touch's water by distance, `Table.width` per touch.
        var profiles: [Float] = [0]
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
    /// A touch's rings: s they last, and how many at once.
    static let dropLife: CFTimeInterval = 1.2
    static let maxDrops = 6
    /// A finger held still this long (s) has touched the water; a tap
    /// touches it as it lifts.
    static let hold: CFTimeInterval = 0.15
    /// pt a finger may wander and still be a tap or a hold.
    static let still: CGFloat = 10

    /// The water's slope after a touch, by distance (rows of `width`
    /// samples `step` pt apart) and age (`rows` rows, `fps` a second);
    /// stored companded, sign × sqrt(|slope| / `clip`), as a signed byte
    /// + 128. Written by the solver in scripts/touch-ripple-table.py.
    enum Table {
        static let width = 768
        static let rows = 288
        static let step: Float = 480.0 / 768.0
        static let fps = 240.0
        static let clip: Float = 2
        static let bytes: [UInt8]? = {
            guard let url = Bundle.main.url(forResource: "TouchRippleTable", withExtension: "bin"),
                  let data = try? Data(contentsOf: url), data.count == width * rows else { return nil }
            return [UInt8](data)
        }()
        static let decode: [Float] = (0..<256).map { b in
            let v = Float(Int(b) - 128) / 127
            return v * abs(v) * clip
        }
    }

    private struct Point {
        var at: CGPoint
        var born: CFTimeInterval
        /// pt/s its ring spreads: a third of the finger's speed, which
        /// opens the V to the angle of a real wake.
        var spread: Float
        var strength: Float
        var linked: Bool
    }

    private struct Drop {
        var at: CGPoint
        var born: CFTimeInterval
        var strength: Float
    }

    @ObservationIgnored private var path: [Point] = []
    @ObservationIgnored private var drops: [Drop] = []
    /// A finger that has touched down and not yet slid: where, and whether
    /// it has touched the water yet.
    @ObservationIgnored private var pressed: (at: CGPoint, touched: Bool)?
    @ObservationIgnored private var holding: DispatchWorkItem?
    @ObservationIgnored private var finger: CGPoint?
    @ObservationIgnored private var velocity = CGPoint.zero
    @ObservationIgnored private var collarStrength: Float = 0
    @ObservationIgnored private var link: CADisplayLink?
    @ObservationIgnored private var lastTick: CFTimeInterval = 0
    #if DEBUG
    @ObservationIgnored private var stroke: (from: CGPoint, to: CGPoint, at: CFTimeInterval)?
    @ObservationIgnored private var tap: (at: CGPoint, lift: CFTimeInterval)?
    #endif

    /// One step of the scroll view's pan, in window space.
    func track(_ pan: UIPanGestureRecognizer) {
        let at = pan.location(in: nil)
        switch pan.state {
        case .began:
            // A slide, not a touch.
            unpress()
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

    /// `ALMA_DEV_TOUCH_TAP=<seconds>`: a fingertip touching the middle of
    /// the window on that beat and lifting after `hold` s.
    func devTap(in bounds: CGRect, hold: CFTimeInterval) {
        let at = CGPoint(x: bounds.midX, y: bounds.minY + bounds.height * 0.42)
        tap = (at, CACurrentMediaTime() + hold)
        press(at)
        wake()
    }
    #endif

    /// A finger touched down at `at` (window space). It touches the water
    /// once it has held still a moment, or as it lifts from a tap; a slide
    /// leaves a wake instead (`track`).
    func press(_ at: CGPoint) {
        unpress()
        pressed = (at, false)
        let work = DispatchWorkItem { [weak self] in
            MainActor.assumeIsolated {
                guard let self, let p = self.pressed, !p.touched else { return }
                self.pressed?.touched = true
                self.touch(p.at)
            }
        }
        holding = work
        DispatchQueue.main.asyncAfter(deadline: .now() + Self.hold, execute: work)
    }

    /// The pressed finger is at `at`: gone far enough, it slides.
    func pressMoved(_ at: CGPoint) {
        guard let p = pressed, hypot(at.x - p.at.x, at.y - p.at.y) >= Self.still else { return }
        unpress()
    }

    /// The pressed finger lifted at `at`.
    func release(_ at: CGPoint) {
        if let p = pressed, !p.touched, hypot(at.x - p.at.x, at.y - p.at.y) < Self.still { touch(p.at) }
        unpress()
    }

    func unpress() {
        holding?.cancel()
        holding = nil
        pressed = nil
    }

    /// A fingertip dips into the water at `at`.
    private func touch(_ at: CGPoint) {
        guard Table.bytes != nil else { return }
        drops.append(Drop(at: at, born: CACurrentMediaTime(), strength: 1))
        if drops.count > Self.maxDrops { drops.removeFirst(drops.count - Self.maxDrops) }
        wake()
        publish()
    }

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
        if let t = tap, now >= t.lift {
            tap = nil
            release(t.at)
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
        drops.removeAll { now - $0.born >= Self.dropLife }
        trim()
        if finger == nil && path.isEmpty && drops.isEmpty && collarStrength < 0.01 && pressed == nil {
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
        var rings: [Float] = []
        var profiles: [Float] = []
        if let table = Table.bytes, !drops.isEmpty {
            rings.reserveCapacity(drops.count * 4)
            profiles.reserveCapacity(drops.count * Table.width)
            for d in drops {
                let age = max(0, now - d.born)
                let row = min(Table.rows - 1, Int((age * Table.fps).rounded()))
                let p = SIMD2<Float>(Float(d.at.x), Float(d.at.y))
                rings += [p.x, p.y, d.strength, 0]
                profiles += table[row * Table.width ..< (row + 1) * Table.width].map { Table.decode[Int($0)] }
                // The quickest ripples run out at about 700 pt/s.
                let reach = min(Float(Table.width) * Table.step, 40 + 720 * Float(age))
                lo = pointwiseMin(lo, p - reach)
                hi = pointwiseMax(hi, p + reach)
            }
        }
        if wake.isEmpty { wake = [0, 0, 0, -1] }
        if rings.isEmpty { rings = [0, 0, 0, 0]; profiles = [0] }
        state = State(wake: wake, box: SIMD4<Float>(lo.x, lo.y, hi.x, hi.y), head: head, heading: heading,
                      drops: rings, profiles: profiles, moving: true)
    }

    private func smoothstep(_ a: Float, _ b: Float, _ x: Float) -> Float {
        let t = min(1, max(0, (x - a) / (b - a)))
        return t * t * (3 - 2 * t)
    }

    private func calm() {
        link?.invalidate()
        link = nil
        path.removeAll()
        drops.removeAll()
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
         .float2(heading.x, heading.y), .floatArray(drops), .floatArray(profiles)]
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
/// (an extra target on it: nothing to win or lose against the scroll), and
/// watches its fingers for a touch that does not slide (`TouchWatch`).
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
        weak var ripples: TouchRipples? {
            didSet { watch.ripples = ripples }
        }
        private weak var pan: UIPanGestureRecognizer?
        private let watch = TouchWatch()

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
            scroll.addGestureRecognizer(watch)
            #if DEBUG
            NSLog("TouchRipple: listening to %@", String(describing: type(of: scroll)))
            let env = ProcessInfo.processInfo.environment
            if dev == nil, let beat = env["ALMA_DEV_TOUCH_RIPPLE"].flatMap(Double.init) {
                dev = Timer.scheduledTimer(withTimeInterval: beat, repeats: true) { [weak self] _ in
                    MainActor.assumeIsolated {
                        guard let self, let w = self.window else { return }
                        self.ripples?.devStroke(across: w.bounds)
                    }
                }
            }
            if dev == nil, let beat = env["ALMA_DEV_TOUCH_TAP"].flatMap(Double.init) {
                let hold = env["ALMA_DEV_TOUCH_HOLD"].flatMap(Double.init) ?? 0.08
                dev = Timer.scheduledTimer(withTimeInterval: beat, repeats: true) { [weak self] _ in
                    MainActor.assumeIsolated {
                        guard let self, let w = self.window else { return }
                        self.ripples?.devTap(in: w.bounds, hold: hold)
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
            watch.view?.removeGestureRecognizer(watch)
        }

        @objc private func moved(_ g: UIPanGestureRecognizer) {
            #if DEBUG
            if g.state == .began { NSLog("TouchRipple: pan began") }
            #endif
            ripples?.track(g)
        }
    }
}

/// Watches one finger on the scroll view for a touch that does not slide: it
/// never recognizes, never delays or cancels a touch, and can neither stop
/// another gesture nor be stopped by one, so the scroll, taps, long presses
/// and text selection go on exactly as without it.
final class TouchWatch: UIGestureRecognizer, UIGestureRecognizerDelegate {
    weak var ripples: TouchRipples?
    private weak var touch: UITouch?

    init() {
        super.init(target: nil, action: nil)
        cancelsTouchesInView = false
        delaysTouchesBegan = false
        delaysTouchesEnded = false
        delegate = self
    }

    override func canPrevent(_ other: UIGestureRecognizer) -> Bool { false }
    override func canBePrevented(by other: UIGestureRecognizer) -> Bool { false }

    func gestureRecognizer(_ g: UIGestureRecognizer, shouldRecognizeSimultaneouslyWith other: UIGestureRecognizer) -> Bool {
        true
    }

    override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent) {
        guard let t = touches.first else { return }
        if touch != nil {
            // A second finger: neither is a touch on still water.
            ripples?.unpress()
            return
        }
        touch = t
        ripples?.press(t.location(in: nil))
    }

    override func touchesMoved(_ touches: Set<UITouch>, with event: UIEvent) {
        guard let t = touch, touches.contains(t) else { return }
        ripples?.pressMoved(t.location(in: nil))
    }

    override func touchesEnded(_ touches: Set<UITouch>, with event: UIEvent) {
        guard let t = touch, touches.contains(t) else { return }
        ripples?.release(t.location(in: nil))
        done()
    }

    override func touchesCancelled(_ touches: Set<UITouch>, with event: UIEvent) {
        guard let t = touch, touches.contains(t) else { return }
        ripples?.unpress()
        done()
    }

    private func done() {
        touch = nil
        // Done with this sequence: ready for the next touch.
        state = .failed
    }

    override func reset() {
        super.reset()
        if touch != nil { ripples?.unpress() }
        touch = nil
    }
}
