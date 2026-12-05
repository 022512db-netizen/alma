import SwiftUI
import UIKit

/// Firewood: rounds to split on the chopping block while an agent works.
/// The block is seen from in front and above. Dragging sideways turns the
/// wood on the block; a tap sends the axe down where it lands, and the
/// blade parts whatever piece it falls on along its own edge — a line
/// straight across the screen — so turning the wood picks the way it
/// splits. A whole round of tough wood wants a second blow on the same
/// line; a blow that would only shave a sliver off glances away. Pieces
/// down to firewood size tumble off the block, and once it is bare the next
/// round is set up. Every piece is drawn from photographs of its wood (end
/// grain, bark, a split face, `AgentGames/fw-*`) fitted to its shape, so
/// any cut looks like cut wood.
struct FirewoodYard: UIViewRepresentable {
    let sound: PopSound
    let onCount: (_ split: Int) -> Void
    let onSplit: () -> Void

    func makeUIView(context: Context) -> FirewoodView {
        let v = FirewoodView()
        v.sound = sound
        return v
    }

    func updateUIView(_ v: FirewoodView, context: Context) {
        v.onCount = onCount
        v.onSplit = onSplit
    }
}

/// The photographs, decoded once, on first use (the tip warms them off the
/// main thread while the game is only offered).
enum FirewoodArt {
    nonisolated static let woods = ["oak", "birch", "pine", "ash"]

    nonisolated(unsafe) static let ground = image("fw-ground")
    nonisolated(unsafe) static let block = image("fw-block")
    nonisolated(unsafe) static let axe = image("axe")
    /// A round's sawn end, seen square on, bark ring and all.
    nonisolated(unsafe) static let ends = woods.map { image("fw-end-\($0)") }
    /// Its bark, laid flat; the strip repeats, mirrored, so it wraps.
    nonisolated(unsafe) static let barks = woods.map { image("fw-bark-\($0)") }
    /// A face split along the grain, fibres running up and down.
    nonisolated(unsafe) static let split = image("fw-split")

    /// Touches them all, so the first swing doesn't wait on the disk.
    nonisolated static func warm() { _ = (ground, block, axe, ends, barks, split) }

    nonisolated private static func image(_ name: String, _ ext: String = "webp") -> CGImage? {
        guard let url = Bundle.main.url(forResource: name, withExtension: ext, subdirectory: "AgentGames") else { return nil }
        return UIImage(contentsOfFile: url.path)?.preparingForDisplay()?.cgImage
    }
}

/// A piece of a round in the round's own frame: radius 1, x to the right
/// and y toward the viewer before the wood is turned. Always convex.
struct FirewoodPiece: Codable, Equatable {
    /// Corners in order; edge i runs from corner i to the next.
    var pts: [CGPoint]
    /// Whether edge i is the round's bark, or else a split face.
    var bark: [Bool]
    /// How far it has been knocked from where it grew.
    var off: CGPoint = .zero

    static func round(sides: Int = 96) -> FirewoodPiece {
        let pts = (0..<sides).map { i -> CGPoint in
            let a = CGFloat(i) / CGFloat(sides) * 2 * .pi
            return CGPoint(x: cos(a), y: sin(a))
        }
        return FirewoodPiece(pts: pts, bark: Array(repeating: true, count: sides))
    }

    static let wholeArea = round().area

    var area: CGFloat {
        var s: CGFloat = 0
        for i in pts.indices {
            let a = pts[i], b = pts[(i + 1) % pts.count]
            s += a.x * b.y - b.x * a.y
        }
        return abs(s) / 2
    }

    /// Where it sits, offset included.
    var middle: CGPoint {
        let n = CGFloat(max(pts.count, 1))
        return CGPoint(x: pts.reduce(0) { $0 + $1.x } / n + off.x, y: pts.reduce(0) { $0 + $1.y } / n + off.y)
    }

    /// Whether p (offset included) is on it.
    func contains(_ p: CGPoint) -> Bool {
        let q = CGPoint(x: p.x - off.x, y: p.y - off.y)
        var sign: CGFloat = 0
        for i in pts.indices {
            let a = pts[i], b = pts[(i + 1) % pts.count]
            let cr = (b.x - a.x) * (q.y - a.y) - (b.y - a.y) * (q.x - a.x)
            if cr == 0 { continue }
            if sign == 0 { sign = cr } else if (cr > 0) != (sign > 0) { return false }
        }
        return true
    }

    /// The two pieces either side of the line n·p = c (offset not
    /// included), the new edges split faces; nil when the line misses.
    func cut(n: CGPoint, c: CGFloat) -> (FirewoodPiece, FirewoodPiece)? {
        var a: [(CGPoint, Bool)] = [], b: [(CGPoint, Bool)] = []
        let d = pts.map { p -> CGFloat in
            let v = n.x * p.x + n.y * p.y - c
            return abs(v) < 1e-7 ? 1e-7 : v
        }
        for i in pts.indices {
            let j = (i + 1) % pts.count
            let p = pts[i], f = bark[i]
            if d[i] < 0 { a.append((p, f)) } else { b.append((p, f)) }
            if (d[i] < 0) != (d[j] < 0) {
                let t = d[i] / (d[i] - d[j])
                let x = CGPoint(x: p.x + (pts[j].x - p.x) * t, y: p.y + (pts[j].y - p.y) * t)
                if d[i] < 0 {
                    a.append((x, false)); b.append((x, f))
                } else {
                    b.append((x, false)); a.append((x, f))
                }
            }
        }
        guard a.count >= 3, b.count >= 3 else { return nil }
        return (FirewoodPiece(pts: a.map(\.0), bark: a.map(\.1), off: off),
                FirewoodPiece(pts: b.map(\.0), bark: b.map(\.1), off: off))
    }
}

/// Draws the wood on the block; the yard redraws it as it turns.
private final class WoodCanvas: UIView {
    var paint: ((CGContext) -> Void)?

    override init(frame: CGRect) {
        super.init(frame: frame)
        isOpaque = false
        backgroundColor = .clear
        isUserInteractionEnabled = false
        contentMode = .redraw
        layer.actions = ["position": NSNull(), "bounds": NSNull(), "contents": NSNull()]
    }

    required init?(coder: NSCoder) { fatalError() }

    override func draw(_ rect: CGRect) {
        guard let ctx = UIGraphicsGetCurrentContext() else { return }
        paint?(ctx)
    }
}

final class FirewoodView: UIView, UIGestureRecognizerDelegate {
    /// A blow that didn't get through yet: the line it fell on, in the
    /// round's frame, and how many it has had.
    struct Crack: Codable {
        var n: CGPoint
        var c: CGFloat
        var hits: Int
    }

    /// The wood on the block as it was left, and the count.
    struct Saved: Codable {
        var wood: Int
        var turn: CGFloat
        var pieces: [FirewoodPiece]
        var crack: Crack?
        var split: Int
        var taught: Bool?
    }

    static let savedKey = "agentGames.firewood.pile"
    /// The count from before the wood could be turned.
    static let oldKey = "agentGames.firewood.state"
    /// Blows a whole round takes along one line: oak, birch, pine, ash.
    static let toughness = [2, 1, 1, 2]
    /// What the fresh split face of each looks like over the photo.
    static let tints: [UIColor] = [
        UIColor(red: 0.88, green: 0.70, blue: 0.50, alpha: 1),
        UIColor(red: 1.00, green: 0.97, blue: 0.90, alpha: 1),
        UIColor(red: 1.00, green: 0.86, blue: 0.62, alpha: 1),
        UIColor(red: 0.97, green: 0.92, blue: 0.82, alpha: 1),
    ]
    /// A round's height, in its radii.
    static let tall: CGFloat = 0.85
    /// Pieces this small (of a whole round) are firewood and go.
    static let done: CGFloat = 0.27
    /// A blow that would cut off less than this glances.
    static let sliver: CGFloat = 0.03
    /// How far a split pushes the halves apart, in radii.
    static let gap: CGFloat = 0.075

    /// The block's photo: its height for its width, where the middle of its
    /// top is and the top's half-height, as fractions of the width.
    private static let blockAspect: CGFloat = 1112.0 / 1294.0
    private static let blockMid: CGFloat = 0.360
    private static let blockRY: CGFloat = 0.360
    /// How far the camera looks down: the top of a round is a circle
    /// squashed to this.
    private static let tilt: CGFloat = 0.723

    var sound: PopSound?
    var onCount: ((Int) -> Void)? { didSet { onCount?(state.split) } }
    var onSplit: (() -> Void)?

    private var state: Saved
    private let ground = CALayer()
    private let shade = CALayer()
    private let blockShadow = CAGradientLayer()
    private let block = CALayer()
    private let canvas = WoodCanvas()
    private let axe = CALayer()
    private let hint = UILabel()
    private let hintBox = UIView()
    private var sprites: [Sprite] = []
    /// Offsets the pieces are drawn at, easing to where they were knocked.
    private var shown: [CGPoint] = []
    private var link: CADisplayLink?
    private var last: CFTimeInterval = 0
    /// Spin left in the wood after a flick, radians a second.
    private var spin: CGFloat = 0
    private var notch = 0
    private var lastNotch: CFTimeInterval = 0
    private var swinging = false
    private var settingUp = false
    private var queued: CGPoint?
    private var hasTurned = false
    private let thud = UIImpactFeedbackGenerator(style: .heavy)
    private let snap = UIImpactFeedbackGenerator(style: .rigid)
    private let knock = UIImpactFeedbackGenerator(style: .light)
    private let tick = UISelectionFeedbackGenerator()

    /// Scene geometry, from the last layout: the middle of a round's top,
    /// its radius on screen, the height of its side, the block's top.
    private var cx: CGFloat = 0
    private var topY: CGFloat = 0
    private var radius: CGFloat = 0
    private var wall: CGFloat = 0
    private var blockMid = CGPoint.zero
    private var blockR = CGSize.zero
    private var restX: CGFloat?

    private struct Sprite {
        let layer: CALayer
        var v: CGVector
        var spin: CGFloat
        var angle: CGFloat
        var floor: CGFloat
        var landed: CFTimeInterval?
        let loud: Bool
    }

    /// The axe's photo: where its edge and its grip are, as fractions.
    private static let blade = CGPoint(x: 0.118, y: 0.979)
    private static let grip = CGPoint(x: 0.969, y: 0.392)
    /// Raised and ready; drawn back; in the wood.
    private static let rest: CGFloat = 0.62
    private static let windUp: CGFloat = 1.02

    init() {
        state = Self.load()
        shown = state.pieces.map(\.off)
        super.init(frame: .zero)
        clipsToBounds = true
        ground.contentsGravity = .resizeAspectFill
        ground.masksToBounds = true
        blockShadow.type = .radial
        blockShadow.colors = [UIColor(white: 0, alpha: 0.55).cgColor, UIColor(white: 0, alpha: 0).cgColor]
        blockShadow.startPoint = CGPoint(x: 0.5, y: 0.5)
        blockShadow.endPoint = CGPoint(x: 1, y: 1)
        axe.anchorPoint = Self.grip
        for l in [ground, shade, blockShadow, block] { layer.addSublayer(l) }
        addSubview(canvas)
        layer.addSublayer(axe)
        for l in [ground, shade, blockShadow, block, axe] {
            l.actions = ["contents": NSNull(), "position": NSNull(), "bounds": NSNull(), "transform": NSNull(), "opacity": NSNull()]
        }
        ground.contents = FirewoodArt.ground
        block.contents = FirewoodArt.block
        axe.contents = FirewoodArt.axe
        canvas.paint = { [weak self] ctx in self?.paintWood(ctx) }

        hint.text = String(localized: "Drag to turn the wood · Tap where to split")
        hint.font = .preferredFont(forTextStyle: .footnote)
        hint.adjustsFontForContentSizeCategory = true
        hint.textColor = UIColor(white: 1, alpha: 0.92)
        hint.textAlignment = .center
        hintBox.backgroundColor = UIColor(white: 0, alpha: 0.38)
        hintBox.isUserInteractionEnabled = false
        hintBox.addSubview(hint)
        addSubview(hintBox)
        hintBox.isHidden = state.taught == true

        let tap = UITapGestureRecognizer(target: self, action: #selector(tapped(_:)))
        addGestureRecognizer(tap)
        let pan = UIPanGestureRecognizer(target: self, action: #selector(panned(_:)))
        pan.delegate = self
        addGestureRecognizer(pan)
        registerForTraitChanges([UITraitUserInterfaceStyle.self]) { (self: FirewoodView, _: UITraitCollection) in self.paintShade() }
        isAccessibilityElement = true
        accessibilityTraits = [.allowsDirectInteraction, .button]
        accessibilityLabel = String(localized: "Firewood")
    }

    required init?(coder: NSCoder) { fatalError() }

    private static func load() -> Saved {
        let d = UserDefaults.standard
        if let data = d.data(forKey: savedKey), var s = try? JSONDecoder().decode(Saved.self, from: data) {
            s.wood = min(max(s.wood, 0), FirewoodArt.woods.count - 1)
            s.split = max(s.split, 0)
            s.pieces = s.pieces.filter { $0.pts.count >= 3 && $0.pts.count == $0.bark.count }
            if s.pieces.isEmpty { s.pieces = [.round()]; s.crack = nil }
            #if DEBUG
            // ALMA_DEV_FIREWOOD=fresh: a whole round of pine, square on,
            // the count kept — for a test that aims at the middle.
            if ProcessInfo.processInfo.environment["ALMA_DEV_FIREWOOD"]?.contains("fresh") == true {
                s.wood = 2; s.turn = 0; s.pieces = [.round()]; s.crack = nil
            }
            #endif
            return s
        }
        // Rounds split before the wood could be turned still count.
        struct Old: Codable { var split: Int }
        let old = d.data(forKey: oldKey).flatMap { try? JSONDecoder().decode(Old.self, from: $0) }?.split ?? 0
        return Saved(wood: .random(in: 0..<FirewoodArt.woods.count), turn: .random(in: 0..<(2 * .pi)),
                     pieces: [.round()], crack: nil, split: max(old, 0), taught: nil)
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        guard bounds.width > 0, bounds.height > 0, !swinging else { return }
        let W = bounds.width, H = bounds.height, scale = traitCollection.displayScale
        for l in [ground, shade, block, axe] { l.contentsScale = scale }
        ground.frame = bounds
        shade.frame = bounds
        paintShade()

        // The block stands on the ground near the bottom.
        let bw = min(W * 0.94, H * 0.58 / Self.blockAspect), bh = bw * Self.blockAspect
        block.frame = CGRect(x: (W - bw) / 2, y: H - bh - H * 0.03, width: bw, height: bh)
        blockShadow.frame = CGRect(x: block.frame.minX - bw * 0.05, y: block.frame.maxY - bh * 0.24, width: bw * 1.1, height: bh * 0.36)
        blockMid = CGPoint(x: W / 2, y: block.frame.minY + bw * Self.blockMid)
        blockR = CGSize(width: bw / 2, height: bw * Self.blockRY)

        // The round stands in the middle of the block's top.
        radius = bw / 2 * 0.62
        wall = Self.tall * radius * sqrt(1 - Self.tilt * Self.tilt)
        cx = W / 2
        topY = blockMid.y - wall
        let k = Self.tilt
        canvas.frame = CGRect(x: cx - radius * 1.45, y: topY - radius * k * 1.45 - 8,
                              width: radius * 2.9, height: radius * k * 2.9 + wall + 24)
        canvas.setNeedsDisplay()

        // The axe: its grip off the right edge, its edge over the wood.
        let aw = W * 0.74, ah = aw * 328 / 976
        axe.bounds = CGRect(x: 0, y: 0, width: aw, height: ah)
        axe.position = axePosition(CGPoint(x: restX ?? cx + radius * 0.15, y: topY))
        axe.setAffineTransform(CGAffineTransform(rotationAngle: Self.rest))

        let size = hint.sizeThatFits(CGSize(width: W - 48, height: 100))
        hintBox.frame = CGRect(x: (W - size.width - 24) / 2, y: 14, width: size.width + 24, height: size.height + 12)
        hint.frame = hintBox.bounds
        hintBox.layer.cornerRadius = hintBox.bounds.height / 2
        onCount?(state.split)
    }

    private func paintShade() {
        let dark = traitCollection.userInterfaceStyle == .dark
        shade.backgroundColor = UIColor(white: 0, alpha: dark ? 0.45 : 0.06).cgColor
    }

    /// Where the axe's grip goes for its edge to be at p, the handle level.
    private func axePosition(_ p: CGPoint) -> CGPoint {
        let aw = axe.bounds.width, ah = axe.bounds.height
        return CGPoint(x: p.x + (Self.grip.x - Self.blade.x) * aw, y: p.y + (Self.grip.y - Self.blade.y) * ah)
    }

    // MARK: Drawing

    /// The round's frame → the view, for a piece knocked by off.
    private func place(_ off: CGPoint) -> CGAffineTransform {
        let c = cos(state.turn), s = sin(state.turn), r = radius, k = Self.tilt
        return CGAffineTransform(a: r * c, b: r * k * s, c: -r * s, d: r * k * c,
                                 tx: cx + r * (c * off.x - s * off.y), ty: topY + r * k * (s * off.x + c * off.y))
    }

    /// A direction in the round's frame, turned as the wood is.
    private func turned(_ v: CGPoint) -> CGPoint {
        let c = cos(state.turn), s = sin(state.turn)
        return CGPoint(x: v.x * c - v.y * s, y: v.x * s + v.y * c)
    }

    private func paintWood(_ ctx: CGContext) {
        ctx.translateBy(x: -canvas.frame.minX, y: -canvas.frame.minY)
        ctx.interpolationQuality = .medium
        let order = state.pieces.indices.sorted { turned(at($0)).y < turned(at($1)).y }
        // Where each piece meets the block.
        ctx.saveGState()
        ctx.setShadow(offset: CGSize(width: 0, height: 2), blur: 9, color: UIColor(white: 0, alpha: 0.6).cgColor)
        ctx.setFillColor(UIColor(white: 0, alpha: 0.55).cgColor)
        for i in order {
            let t = place(shown[i]).concatenating(CGAffineTransform(translationX: 0, y: wall))
            ctx.addPath(path(state.pieces[i].pts.map { $0.applying(t) }))
        }
        ctx.fillPath()
        ctx.restoreGState()
        for i in order { draw(state.pieces[i], off: shown[i], in: ctx, crack: state.pieces.count == 1 ? state.crack : nil) }
    }

    private func at(_ i: Int) -> CGPoint {
        let p = state.pieces[i].middle
        return CGPoint(x: p.x - state.pieces[i].off.x + shown[i].x, y: p.y - state.pieces[i].off.y + shown[i].y)
    }

    private func path(_ pts: [CGPoint]) -> CGPath {
        let p = CGMutablePath()
        p.addLines(between: pts)
        p.closeSubpath()
        return p
    }

    /// One piece: the sides that face the viewer, bark or split face, lit
    /// by which way they face; then the top, the round's end grain.
    private func draw(_ piece: FirewoodPiece, off: CGPoint, in ctx: CGContext, crack: Crack?) {
        let wood = state.wood
        let t = place(off)
        let top = piece.pts.map { $0.applying(t) }
        let down = CGPoint(x: 0, y: wall)
        let light = CGPoint(x: -0.4, y: 0.92)
        for i in piece.pts.indices {
            let j = (i + 1) % piece.pts.count
            let e = turned(CGPoint(x: piece.pts[j].x - piece.pts[i].x, y: piece.pts[j].y - piece.pts[i].y))
            let len = hypot(e.x, e.y)
            guard len > 1e-6 else { continue }
            let n = CGPoint(x: e.y / len, y: -e.x / len)
            guard n.y > 0.002 else { continue }
            let a = top[i], b = top[j]
            let quad = [a, b, CGPoint(x: b.x + down.x, y: b.y + down.y), CGPoint(x: a.x + down.x, y: a.y + down.y)]
            // Each strip reaches a hair into the next, so no seam shows.
            let ax = (b.x - a.x), ay = (b.y - a.y), al = max(hypot(ax, ay), 0.001)
            let pad = CGPoint(x: ax / al * 0.6, y: ay / al * 0.6)
            let wide = [CGPoint(x: a.x - pad.x, y: a.y - pad.y), CGPoint(x: b.x + pad.x, y: b.y + pad.y),
                        CGPoint(x: b.x + pad.x, y: b.y + pad.y + wall), CGPoint(x: a.x - pad.x, y: a.y - pad.y + wall)]
            let tex: CGImage?
            var u0: CGFloat, u1: CGFloat, vh: CGFloat
            if piece.bark[i] {
                tex = FirewoodArt.barks[wood]
                let w = CGFloat(tex?.width ?? 1024)
                // The strip goes round twice, so a radius is this many pixels.
                let px = w * 2 / (2 * .pi)
                let ta = atan2(piece.pts[i].y, piece.pts[i].x)
                var dt = atan2(piece.pts[j].y, piece.pts[j].x) - ta
                if dt > .pi { dt -= 2 * .pi } else if dt < -.pi { dt += 2 * .pi }
                u0 = (ta + .pi) * px
                u1 = u0 + dt * px
                vh = Self.tall * px
            } else {
                tex = FirewoodArt.split
                let h = CGFloat(tex?.height ?? 512)
                let px = h / Self.tall
                let d = CGPoint(x: (piece.pts[j].x - piece.pts[i].x), y: (piece.pts[j].y - piece.pts[i].y))
                let dl = max(hypot(d.x, d.y), 1e-6)
                // Along the face, from where the line crosses the middle.
                let along = (piece.pts[i].x * d.x + piece.pts[i].y * d.y) / dl
                u0 = (along + 2) * px
                u1 = u0 + dl * px
                vh = h
            }
            if abs(u1 - u0) < 0.01 { u1 = u0 + 0.01 }
            ctx.saveGState()
            ctx.addPath(path(wide))
            ctx.clip()
            if let tex {
                let du = u1 - u0
                ctx.concatenate(CGAffineTransform(a: (b.x - a.x) / du, b: (b.y - a.y) / du, c: 0, d: wall / vh,
                                                  tx: a.x - u0 * (b.x - a.x) / du, ty: a.y - u0 * (b.y - a.y) / du))
                ctx.draw(tex, in: CGRect(x: 0, y: 0, width: tex.width, height: tex.height), byTiling: true)
            }
            ctx.restoreGState()
            ctx.saveGState()
            ctx.addPath(path(quad))
            ctx.clip()
            if !piece.bark[i] {
                ctx.setBlendMode(.multiply)
                ctx.setFillColor(Self.tints[wood].cgColor)
                ctx.fill(ctx.boundingBoxOfClipPath)
                ctx.setBlendMode(.normal)
            }
            let lit = max(0, n.x * light.x + n.y * light.y)
            ctx.setFillColor(UIColor(white: 0, alpha: (piece.bark[i] ? 0.6 : 0.72) - 0.46 * lit).cgColor)
            ctx.fill(ctx.boundingBoxOfClipPath)
            // The lower edge sits in the block's shadow.
            ctx.restoreGState()
        }

        let face = path(top)
        ctx.saveGState()
        ctx.addPath(face)
        ctx.clip()
        if let end = FirewoodArt.ends[wood] {
            let e = CGFloat(end.width)
            ctx.concatenate(CGAffineTransform(a: 2 / e, b: 0, c: 0, d: 2 / e, tx: -1, ty: -1).concatenating(t))
            ctx.draw(end, in: CGRect(x: 0, y: 0, width: e, height: e))
        }
        ctx.restoreGState()

        // Where the top meets a split face, a fine dark line.
        ctx.saveGState()
        ctx.setStrokeColor(UIColor(red: 0.18, green: 0.11, blue: 0.06, alpha: 0.35).cgColor)
        ctx.setLineWidth(0.7)
        for i in piece.pts.indices where !piece.bark[i] {
            ctx.move(to: top[i])
            ctx.addLine(to: top[(i + 1) % top.count])
        }
        ctx.strokePath()
        ctx.restoreGState()

        if let crack { drawCrack(crack, piece: piece, t: t, in: ctx) }
    }

    /// The first blow's split across a round of tough wood, as far as it got.
    private func drawCrack(_ crack: Crack, piece: FirewoodPiece, t: CGAffineTransform, in ctx: CGContext) {
        // Where the line crosses the circle, and its middle.
        let n = crack.n, c = crack.c
        let h = sqrt(max(0, 1 - c * c))
        let mid = CGPoint(x: n.x * c, y: n.y * c), dir = CGPoint(x: -n.y, y: n.x)
        let reach = h * (0.55 + 0.35 * CGFloat(crack.hits) / CGFloat(max(Self.toughness[state.wood], 1)))
        var g = SeededRandom(seed: UInt64(state.split &* 31 &+ crack.hits &+ 7))
        let p = CGMutablePath()
        let steps = 22
        for s in 0...steps {
            let along = -reach + 2 * reach * CGFloat(s) / CGFloat(steps)
            let jig = (g.next() - 0.5) * 0.035
            let q = CGPoint(x: mid.x + dir.x * along + n.x * jig, y: mid.y + dir.y * along + n.y * jig).applying(t)
            if s == 0 { p.move(to: q) } else { p.addLine(to: q) }
        }
        ctx.saveGState()
        ctx.addPath(path(piece.pts.map { $0.applying(t) }))
        ctx.clip()
        ctx.setLineCap(.round)
        ctx.setLineJoin(.round)
        ctx.addPath(p)
        ctx.setStrokeColor(UIColor(red: 0.12, green: 0.07, blue: 0.04, alpha: 0.85).cgColor)
        ctx.setLineWidth(1.8)
        ctx.strokePath()
        ctx.restoreGState()
    }

    // MARK: Turning

    override func gestureRecognizerShouldBegin(_ g: UIGestureRecognizer) -> Bool {
        guard let pan = g as? UIPanGestureRecognizer else { return true }
        let v = pan.velocity(in: self)
        return abs(v.x) > abs(v.y)
    }

    @objc private func panned(_ g: UIPanGestureRecognizer) {
        guard radius > 0 else { return }
        switch g.state {
        case .began:
            spin = 0
            tick.prepare()
        case .changed:
            let dx = g.translation(in: self).x
            g.setTranslation(.zero, in: self)
            // The front of the wood follows the finger.
            turn(by: -dx / radius)
        case .ended, .cancelled:
            spin = UIAccessibility.isReduceMotionEnabled ? 0 : max(-14, min(14, -g.velocity(in: self).x / radius))
            if abs(spin) > 0.3 { run() } else { spin = 0 }
            hasTurned = true
            teach()
            save()
        default: break
        }
    }

    private func turn(by a: CGFloat) {
        state.turn = remainder(state.turn + a, 2 * .pi)
        let n = Int((state.turn / (.pi / 6)).rounded(.down))
        if n != notch {
            notch = n
            let now = CACurrentMediaTime()
            if now - lastNotch > 0.06 {
                lastNotch = now
                tick.selectionChanged()
            }
        }
        canvas.setNeedsDisplay()
    }

    // MARK: Blows

    /// What a tap at p sends the axe onto.
    private struct Aim {
        var strike: CGPoint
        var piece: Int?
        /// The line across the screen it falls along, in the turned frame.
        var line: CGFloat
    }

    private func aim(_ p: CGPoint) -> Aim {
        let k = Self.tilt
        // On a piece's top, or on its side (its top edge is just above).
        var dy: CGFloat = 0
        while dy <= wall + 0.5 {
            let q = CGPoint(x: p.x, y: p.y - dy)
            let w = CGPoint(x: (q.x - cx) / radius, y: (q.y - topY) / (radius * k))
            let c = cos(-state.turn), s = sin(-state.turn)
            let u = CGPoint(x: w.x * c - w.y * s, y: w.x * s + w.y * c)
            // Frontmost first: its side hides what's behind.
            let hit = state.pieces.indices.sorted { turned(at($0)).y > turned(at($1)).y }.first { state.pieces[$0].contains(u) }
            if let hit { return Aim(strike: q, piece: hit, line: w.y) }
            dy += 3
        }
        // Nothing there: the axe goes into the block.
        let rx = blockR.width * 0.88, ry = blockR.height * 0.88
        var d = CGPoint(x: (p.x - blockMid.x) / rx, y: (p.y - blockMid.y) / ry)
        let m = hypot(d.x, d.y)
        if m > 1 { d = CGPoint(x: d.x / m, y: d.y / m) }
        return Aim(strike: CGPoint(x: blockMid.x + d.x * rx, y: blockMid.y + d.y * ry), piece: nil, line: 0)
    }

    @objc private func tapped(_ g: UITapGestureRecognizer) {
        swing(at: g.location(in: self))
    }

    override func accessibilityActivate() -> Bool {
        swing(at: CGPoint(x: cx, y: topY + radius * Self.tilt * 0.1))
        return true
    }

    private func swing(at p: CGPoint) {
        guard bounds.width > 0, radius > 0 else { return }
        if swinging || settingUp { queued = p; return }
        swinging = true
        spin = 0
        sound?.prime()
        thud.prepare()
        snap.prepare()
        let target = aim(p)
        let still = UIAccessibility.isReduceMotionEnabled
        let from = axe.presentation()?.position ?? axe.position
        let to = axePosition(target.strike)
        let duration = still ? 0.12 : 0.27
        let a = CAKeyframeAnimation(keyPath: "transform.rotation.z")
        a.values = [Self.rest, Self.windUp, 0]
        a.keyTimes = [0, 0.42, 1]
        // Drawn back easing out, then falling onto the wood ever faster.
        a.timingFunctions = [CAMediaTimingFunction(controlPoints: 0.23, 1, 0.32, 1), CAMediaTimingFunction(controlPoints: 0.55, 0, 0.9, 0.6)]
        let m = CAKeyframeAnimation(keyPath: "position")
        m.values = [NSValue(cgPoint: from), NSValue(cgPoint: to), NSValue(cgPoint: to)]
        m.keyTimes = [0, 0.42, 1]
        m.timingFunctions = [CAMediaTimingFunction(controlPoints: 0.23, 1, 0.32, 1), CAMediaTimingFunction(name: .linear)]
        let group = CAAnimationGroup()
        group.animations = [a, m]
        group.duration = duration
        axe.position = to
        axe.setAffineTransform(.identity)
        restX = target.strike.x
        CATransaction.begin()
        CATransaction.setCompletionBlock { [weak self] in self?.blow(target) }
        axe.add(group, forKey: "swing")
        CATransaction.commit()
        if !still {
            Task { @MainActor [weak self] in
                try? await Task.sleep(for: .milliseconds(Int(duration * 0.42 * 1000)))
                self?.sound?.swish()
            }
        }
    }

    private func blow(_ aim: Aim) {
        guard let i = aim.piece, i < state.pieces.count else {
            // Into the bare block.
            sound?.knock()
            knock.impactOccurred(intensity: 0.8)
            chips(at: aim.strike, count: 4, tint: UIColor(red: 0.45, green: 0.40, blue: 0.34, alpha: 1))
            lift(after: 0.18)
            return
        }
        let piece = state.pieces[i]
        let n = CGPoint(x: sin(state.turn), y: cos(state.turn))
        let c = aim.line - (n.x * piece.off.x + n.y * piece.off.y)
        let whole = FirewoodPiece.wholeArea
        guard let (a, b) = piece.cut(n: n, c: c), min(a.area, b.area) >= Self.sliver * whole else {
            glance(aim)
            return
        }
        // A whole round of tough wood holds through the first blow.
        let need = piece.area > 0.6 * whole && abs(c) < 0.6 ? Self.toughness[state.wood] : 1
        if need > 1 {
            var hits = 1
            if let cr = state.crack {
                let dot = n.x * cr.n.x + n.y * cr.n.y
                if abs(dot) > cos(0.14), abs(c * (dot < 0 ? -1 : 1) - cr.c) < 0.1 { hits = cr.hits + 1 }
            }
            if hits < need {
                state.crack = Crack(n: n, c: c, hits: hits)
                sound?.chop()
                thud.impactOccurred(intensity: 0.9)
                chips(at: aim.strike, count: 5)
                jolt()
                canvas.setNeedsDisplay()
                save()
                lift(after: 0.16)
                return
            }
        }
        state.crack = nil
        sound?.split()
        snap.impactOccurred(intensity: 1)
        thud.impactOccurred(intensity: 1)
        chips(at: aim.strike, count: 9)

        var left = a, right = b
        left.off = CGPoint(x: left.off.x - n.x * Self.gap, y: left.off.y - n.y * Self.gap)
        right.off = CGPoint(x: right.off.x + n.x * Self.gap, y: right.off.y + n.y * Self.gap)
        let was = shown[i]
        state.pieces.remove(at: i)
        shown.remove(at: i)
        state.split += 1
        for p in [left, right] {
            if p.area <= Self.done * whole {
                tumble(p, from: was)
            } else {
                state.pieces.append(p)
                shown.append(was)
            }
        }
        teach()
        save()
        onSplit?()
        onCount?(state.split)
        canvas.setNeedsDisplay()
        run()

        // Nothing left to stop it: the blade carries on into the block.
        settingUp = state.pieces.isEmpty
        let still = UIAccessibility.isReduceMotionEnabled
        let reach = axe.bounds.width * (Self.grip.x - Self.blade.x)
        let through = -asin(min(0.9, wall * 0.8 / max(reach, 1)))
        let follow = CABasicAnimation(keyPath: "transform.rotation.z")
        follow.fromValue = 0
        follow.toValue = through
        follow.duration = still ? 0 : 0.07
        follow.timingFunction = CAMediaTimingFunction(controlPoints: 0.23, 1, 0.32, 1)
        axe.setAffineTransform(CGAffineTransform(rotationAngle: through))
        axe.add(follow, forKey: "follow")
        lift(after: 0.24, from: through)
        if state.pieces.isEmpty {
            Task { @MainActor [weak self] in
                try? await Task.sleep(for: .milliseconds(still ? 250 : 560))
                self?.setUp()
            }
        }
    }

    /// Too near the edge to bite: the blade skims off with a few chips.
    private func glance(_ aim: Aim) {
        sound?.glance()
        knock.impactOccurred(intensity: 0.7)
        chips(at: aim.strike, count: 3)
        lift(after: 0.12)
    }

    /// The wood shudders on the block.
    private func jolt() {
        let j = CAKeyframeAnimation(keyPath: "position.y")
        let y = canvas.layer.position.y
        j.values = [y, y + 2.5, y]
        j.duration = 0.14
        canvas.layer.add(j, forKey: "jolt")
    }

    /// Back up to rest after the blow.
    private func lift(after delay: CFTimeInterval, from angle: CGFloat = 0) {
        let up = CABasicAnimation(keyPath: "transform.rotation.z")
        up.fromValue = angle
        up.toValue = Self.rest
        up.beginTime = CACurrentMediaTime() + delay
        up.duration = 0.3
        up.fillMode = .backwards
        up.timingFunction = CAMediaTimingFunction(controlPoints: 0.77, 0, 0.175, 1)
        axe.setAffineTransform(CGAffineTransform(rotationAngle: Self.rest))
        CATransaction.begin()
        CATransaction.setCompletionBlock { [weak self] in
            guard let self else { return }
            self.swinging = false
            if !self.settingUp, let q = self.queued { self.queued = nil; self.swing(at: q) }
        }
        axe.add(up, forKey: "lift")
        CATransaction.commit()
    }

    /// The next round is put on the block: it drops on, rocks and settles.
    private func setUp() {
        var next = Int.random(in: 0..<(FirewoodArt.woods.count - 1))
        if next >= state.wood { next += 1 }
        state.wood = next
        state.pieces = [.round()]
        shown = [.zero]
        state.crack = nil
        save()
        canvas.setNeedsDisplay()
        if UIAccessibility.isReduceMotionEnabled {
            let f = CABasicAnimation(keyPath: "opacity")
            f.fromValue = 0
            f.duration = 0.2
            canvas.layer.add(f, forKey: "in")
            settingUp = false
            return
        }
        let drop = CASpringAnimation(keyPath: "position.y")
        drop.fromValue = canvas.layer.position.y - radius * 1.2
        drop.toValue = canvas.layer.position.y
        drop.mass = 1
        drop.stiffness = 520
        drop.damping = 18
        drop.duration = drop.settlingDuration
        let fade = CABasicAnimation(keyPath: "opacity")
        fade.fromValue = 0
        fade.duration = 0.08
        canvas.layer.add(drop, forKey: "drop")
        canvas.layer.add(fade, forKey: "fade")
        Task { @MainActor [weak self] in
            try? await Task.sleep(for: .milliseconds(150))
            guard let self else { return }
            self.sound?.knock()
            self.knock.impactOccurred(intensity: 0.6)
            self.settingUp = false
            if !self.swinging, let q = self.queued { self.queued = nil; self.swing(at: q) }
        }
    }

    /// A piece of firewood off the block: drawn once as it is, then thrown
    /// clear to its own side.
    private func tumble(_ piece: FirewoodPiece, from: CGPoint) {
        let t = place(piece.off)
        let top = piece.pts.map { $0.applying(t) }
        var box = path(top).boundingBox
        box.size.height += wall
        box = box.insetBy(dx: -4, dy: -4).integral
        let format = UIGraphicsImageRendererFormat()
        format.scale = traitCollection.displayScale
        let img = UIGraphicsImageRenderer(size: box.size, format: format).image { r in
            let ctx = r.cgContext
            ctx.translateBy(x: -box.minX, y: -box.minY)
            ctx.interpolationQuality = .medium
            draw(piece, off: piece.off, in: ctx, crack: nil)
        }
        let l = CALayer()
        l.contents = img.cgImage
        l.contentsScale = traitCollection.displayScale
        l.frame = box
        l.actions = ["position": NSNull(), "transform": NSNull(), "opacity": NSNull()]
        layer.insertSublayer(l, below: axe)
        let side: CGFloat = {
            let x = turned(piece.middle).x
            return abs(x) < 0.05 ? (Bool.random() ? 1 : -1) : (x > 0 ? 1 : -1)
        }()
        let still = UIAccessibility.isReduceMotionEnabled
        let front = turned(piece.middle).y
        sprites.append(Sprite(layer: l,
                              v: still ? .zero : CGVector(dx: side * .random(in: 190...280), dy: -.random(in: 360...460) + front * 60),
                              spin: still ? 0 : side * .random(in: 2.4...4.2), angle: 0,
                              floor: block.frame.maxY - block.frame.height * 0.05 + .random(in: -6...14),
                              landed: nil, loud: true))
    }

    /// Splinters off the blow.
    private func chips(at p: CGPoint, count: Int, tint: UIColor? = nil) {
        guard !UIAccessibility.isReduceMotionEnabled else { return }
        let base = tint ?? Self.tints[state.wood]
        var r: CGFloat = 0, g: CGFloat = 0, b: CGFloat = 0, a: CGFloat = 0
        base.getRed(&r, green: &g, blue: &b, alpha: &a)
        for _ in 0..<count {
            let l = CALayer()
            let w = CGFloat.random(in: 2...5), h = CGFloat.random(in: 5...11)
            l.bounds = CGRect(x: 0, y: 0, width: w, height: h)
            l.cornerRadius = 1
            let tone = CGFloat.random(in: 0.78...0.95)
            l.backgroundColor = UIColor(red: r * tone, green: g * tone * 0.95, blue: b * tone * 0.9, alpha: 1).cgColor
            l.position = CGPoint(x: p.x + .random(in: -8...8), y: p.y + 1)
            l.actions = ["position": NSNull(), "transform": NSNull(), "opacity": NSNull()]
            layer.insertSublayer(l, below: axe)
            let dir: CGFloat = Bool.random() ? 1 : -1
            sprites.append(Sprite(layer: l, v: CGVector(dx: dir * .random(in: 60...220), dy: -.random(in: 160...420)),
                                  spin: .random(in: -14...14), angle: .random(in: 0...6),
                                  floor: block.frame.maxY + .random(in: -10...22), landed: nil, loud: false))
        }
        run()
    }

    private func teach() {
        guard state.taught != true, hasTurned, state.split > 0 else { return }
        state.taught = true
        UIView.animate(withDuration: 0.3) { self.hintBox.alpha = 0 } completion: { _ in self.hintBox.isHidden = true }
    }

    // MARK: Frames

    private func run() {
        guard link == nil else { return }
        last = CACurrentMediaTime()
        let l = CADisplayLink(target: self, selector: #selector(step))
        l.add(to: .main, forMode: .common)
        link = l
    }

    @objc private func step() {
        let now = CACurrentMediaTime(), dt = CGFloat(min(now - last, 1.0 / 30))
        last = now
        var busy = false
        if spin != 0 {
            turn(by: spin * dt)
            spin *= exp(-4.5 * dt)
            if abs(spin) < 0.08 { spin = 0; save() }
            busy = true
        }
        // The halves of a split part a little.
        var moved = false
        for i in shown.indices where i < state.pieces.count {
            let to = state.pieces[i].off
            let d = CGPoint(x: to.x - shown[i].x, y: to.y - shown[i].y)
            if abs(d.x) + abs(d.y) > 0.0005 {
                let f = min(1, dt * 18)
                shown[i] = CGPoint(x: shown[i].x + d.x * f, y: shown[i].y + d.y * f)
                moved = true
            } else if d != .zero {
                shown[i] = to
                moved = true
            }
        }
        if moved { canvas.setNeedsDisplay(); busy = true }
        let still = UIAccessibility.isReduceMotionEnabled
        for i in sprites.indices.reversed() {
            var p = sprites[i]
            if still {
                p.layer.opacity -= Float(dt * 4)
            } else if let landed = p.landed {
                if now - landed > 1.1 { p.layer.opacity -= Float(dt * 3) }
            } else {
                p.v.dy += 2100 * dt
                p.layer.position.x += p.v.dx * dt
                p.layer.position.y += p.v.dy * dt
                p.angle += p.spin * dt
                if p.layer.position.y >= p.floor {
                    p.layer.position.y = p.floor
                    if p.v.dy > 260 {
                        if p.loud { sound?.clatter() }
                        // One low bounce, most of the spin lost to the ground.
                        p.v.dy *= -0.22
                        p.v.dx *= 0.45
                        p.spin *= 0.3
                    } else {
                        p.v = .zero
                        p.landed = now
                    }
                }
                p.layer.setAffineTransform(CGAffineTransform(rotationAngle: p.angle))
            }
            sprites[i] = p
            let gone = p.layer.opacity <= 0 || p.layer.frame.minY > bounds.height || p.layer.frame.maxX < 0 || p.layer.frame.minX > bounds.width
            if gone {
                p.layer.removeFromSuperlayer()
                sprites.remove(at: i)
            }
        }
        if !sprites.isEmpty { busy = true }
        if !busy {
            link?.invalidate()
            link = nil
        }
    }

    private func save() {
        if let data = try? JSONEncoder().encode(state) { UserDefaults.standard.set(data, forKey: Self.savedKey) }
    }

    override func willMove(toWindow newWindow: UIWindow?) {
        super.willMove(toWindow: newWindow)
        if newWindow == nil {
            link?.invalidate()
            link = nil
            spin = 0
            shown = state.pieces.map(\.off)
            for p in sprites { p.layer.removeFromSuperlayer() }
            sprites = []
            save()
        }
    }

    #if DEBUG
    /// ALMA_DEV_FIREWOOD=swing: one blow a little after it opens, for a
    /// still; =loop: blows and turns by turns, for a recording; =turn:
    /// the wood turned a quarter, no blow; =ellipse: the block's top drawn
    /// over it, to line the art up.
    override func didMoveToWindow() {
        super.didMoveToWindow()
        let dev = ProcessInfo.processInfo.environment["ALMA_DEV_FIREWOOD"] ?? ""
        guard window != nil, !dev.isEmpty else { return }
        if dev.contains("ellipse") {
            Task { @MainActor [weak self] in
                try? await Task.sleep(for: .seconds(0.5))
                guard let self else { return }
                let l = CAShapeLayer()
                l.path = UIBezierPath(ovalIn: CGRect(x: self.blockMid.x - self.blockR.width, y: self.blockMid.y - self.blockR.height,
                                                     width: self.blockR.width * 2, height: self.blockR.height * 2)).cgPath
                l.fillColor = nil
                l.strokeColor = UIColor.systemRed.cgColor
                l.lineWidth = 1
                self.layer.addSublayer(l)
            }
        }
        guard dev.contains("swing") || dev.contains("loop") || dev.contains("turn") else { return }
        Task { @MainActor [weak self] in
            try? await Task.sleep(for: .seconds(1.5))
            if dev.contains("turn") { self?.turn(by: .pi / 2) }
            guard dev.contains("swing") || dev.contains("loop") else { return }
            var g = SeededRandom(seed: 5)
            repeat {
                guard let self, self.window != nil else { return }
                // Twice on one spot, as a tough round wants, then turn it.
                let p = CGPoint(x: self.cx + self.radius * (g.next() - 0.5) * 0.7,
                                y: self.topY + self.radius * Self.tilt * (g.next() - 0.5) * 0.5)
                for _ in 0..<2 {
                    self.swing(at: p)
                    try? await Task.sleep(for: .seconds(0.75))
                }
                if dev.contains("loop") {
                    for _ in 0..<24 {
                        self.turn(by: 0.05)
                        try? await Task.sleep(for: .milliseconds(16))
                    }
                }
            } while dev.contains("loop")
        }
    }
    #endif
}
