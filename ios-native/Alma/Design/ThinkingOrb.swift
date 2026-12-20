// The desktop's thinking orb, drawn natively. A dotted sphere whose bands
// scramble a quarter turn at a time and then click back solved — the
// `solving` state of the `thinking-orbs` canvas the desktop shows beside
// "Thinking…" (src/components/ui/loading-orb.tsx). Same geometry, same
// inline-size tuning (the 20px preset shown at 16), same monochrome ink:
// dark dots on light, light dots on dark, nearer dots larger and darker.
// Plain filled circles on a Canvas — no gradients, no blur, no shading.

import SwiftUI

struct ThinkingOrb: View {
    /// Displayed size in points. The dots are tuned for 16 beside body text.
    var size: CGFloat = 16

    @Environment(\.colorScheme) private var colorScheme
    /// Visual effects off (or Reduce Motion): one still frame.
    @PlainEffects private var reduceMotion

    private static let start = Date()

    var body: some View {
        // At 60, as the dots move: smooth, and half the frames of a 120 Hz
        // panel, while a reply thinks beside a list being scrolled
        // (postmortem 331, 371).
        TimelineView(.animation(minimumInterval: 1.0 / 60, paused: reduceMotion)) { context in
            Canvas(opaque: false, rendersAsynchronously: false) { gc, canvasSize in
                // Reduced motion: the same representative frame the desktop
                // freezes on.
                let t = reduceMotion ? 0.6 : context.date.timeIntervalSince(Self.start) * OrbSolving.speed
                let scale = canvasSize.width / OrbSolving.canvas
                gc.scaleBy(x: scale, y: scale)
                for dot in OrbSolving.frame(at: t) {
                    let grey = colorScheme == .dark ? 1 - dot.ink : dot.ink
                    let rect = CGRect(x: dot.x - dot.r, y: dot.y - dot.r, width: dot.r * 2, height: dot.r * 2)
                    gc.fill(Path(ellipseIn: rect), with: .color(Color(white: grey)))
                }
            }
            .frame(width: size, height: size)
        }
        .opacity(0.8)
        .accessibilityHidden(true)
    }
}

/// Pure geometry for one frame of the solving orb. Ported line for line from
/// the library's `rubik` renderer with its size-20 preset already folded in,
/// so the phone and the desktop show the same object at the same tempo.
enum OrbSolving {
    /// The library renders this state on a 20px canvas and lets CSS shrink it.
    static let canvas: Double = 20
    /// Time multiplier from the 20px preset.
    static let speed: Double = 1.95

    // 20px preset: dot counts scaled by sqrt(0.088), dot radii by 1.9.
    private static let latRings = 4
    private static let lonDensity = 12
    private static let rBase = 0.6 * 1.9
    private static let rDepth = 1.7 * 1.9
    private static let rActive = 0.3 * 1.9
    private static let rMin = 0.3
    private static let inkFar = 0.62
    private static let inkSpan = 0.54
    private static let moveCount = 14
    /// Radius scale for the canvas size: (n / 300) ^ 0.6.
    private static let radiusScale = pow(canvas / 300, 0.6)

    struct Dot {
        var x: Double
        var y: Double
        var z: Double
        var r: Double
        /// 0 = full ink, 1 = paper. Flipped for dark backgrounds by the caller.
        var ink: Double
    }

    /// One quarter-turn of a 0.5-wide slab along one axis.
    private struct Move {
        var axis: Int
        var lo: Double
        var hi: Double
        var angle: Double
    }

    /// Deterministic hash, identical to the library's so the move sequence
    /// matches the desktop's.
    private static func hash(_ a: Double, _ b: Double) -> Double {
        let s = sin(a * 12.9898 + b * 78.233) * 43758.5453
        return s - floor(s)
    }

    private static let moves: [Move] = (0..<moveCount).map { i in
        let s = Double(i)
        let axis = min(2, Int(floor(hash(s, 2.3) * 3)))
        let lo = -1 + 0.5 * Double(min(3, Int(floor(hash(s, 5.9) * 4))))
        let dir: Double = hash(s, 7.7) < 0.5 ? 1 : -1
        return Move(axis: axis, lo: lo, hi: lo + 0.5, angle: dir * .pi / 2)
    }

    /// How far each move has progressed at time `t`: scramble all fourteen in
    /// order, undo them in reverse, rest, repeat. Eased so each click lands.
    private static func progress(at t: Double) -> (amount: [Double], active: Int) {
        let step = 0.42, pause = 1.2
        let n = Double(moveCount)
        let total = 2 * n * step + pause
        // Wrap into [0, total) even for a negative t: the very first frame
        // can be drawn a hair before the clock's start date is captured.
        var e = t.truncatingRemainder(dividingBy: total)
        if e < 0 { e += total }
        var amount = [Double](repeating: 0, count: moveCount)
        var active = -1
        if e < 2 * n * step {
            let l = Int(floor(e / step))
            let v = (e - Double(l) * step) / step
            let x = 1 - pow(1 - min(1, v / 0.7), 3)
            if l < moveCount {
                for g in 0..<l { amount[g] = 1 }
                amount[l] = x
                active = l
            } else {
                let g = 2 * moveCount - 1 - l
                for u in 0..<g { amount[u] = 1 }
                amount[g] = 1 - x
                active = g
            }
        }
        return (amount, active)
    }

    /// Apply every in-progress move to a point on the unit sphere. Returns
    /// whether the currently moving band carried it.
    private static func scramble(_ p: (Double, Double, Double), _ prog: (amount: [Double], active: Int)) -> (Double, Double, Double, Bool) {
        var (a, b, c) = p
        var touched = false
        for (r, m) in moves.enumerated() where prog.amount[r] > 0 {
            let v = m.axis == 0 ? a : m.axis == 1 ? b : c
            if v < m.lo || v >= m.hi { continue }
            if r == prog.active { touched = true }
            let ang = m.angle * prog.amount[r]
            let x = cos(ang), g = sin(ang)
            switch m.axis {
            case 0:
                let u = b * x - c * g
                c = b * g + c * x
                b = u
            case 1:
                let u = a * x + c * g
                c = -a * g + c * x
                a = u
            default:
                let u = a * x - b * g
                b = a * g + b * x
                a = u
            }
        }
        return (a, b, c, touched)
    }

    static func frame(at t: Double) -> [Dot] {
        let cx = canvas / 2, cy = canvas / 2
        let radius = canvas / 2 * 0.82
        let yaw = t * 0.55
        let tilt = 0.35 + 0.1 * sin(t * 0.9)
        let sy = sin(yaw), cyaw = cos(yaw), st = sin(tilt), ct = cos(tilt)
        let prog = progress(at: t)
        var dots: [Dot] = []
        dots.reserveCapacity(40)
        for k in 0...latRings {
            let lat = -Double.pi / 2 + Double(k) / Double(latRings) * .pi
            let cl = cos(lat), sl = sin(lat)
            let count = max(1, Int((abs(cl) * Double(lonDensity)).rounded()))
            for p in 0..<count {
                let lon = Double(p) / Double(count) * 2 * .pi
                let (px, py, pz, touched) = scramble((cl * cos(lon), sl, cl * sin(lon)), prog)
                // Yaw around the vertical axis, then tilt toward the viewer.
                let g = px * cyaw + pz * sy
                let u = -px * sy + pz * cyaw
                let h = py * ct - u * st
                let z = py * st + u * ct
                let depth = (z + 1) / 2
                let r = (rBase + rDepth * depth + (touched ? rActive : 0)) * radiusScale
                dots.append(Dot(x: cx + g * radius,
                                y: cy - h * radius,
                                z: z,
                                r: max(rMin, r),
                                ink: min(1, max(0, inkFar - inkSpan * depth - (touched ? 0.14 : 0)))))
            }
        }
        dots.sort { $0.z < $1.z }
        return dots
    }
}
