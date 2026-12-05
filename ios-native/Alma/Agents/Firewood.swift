import SwiftUI
import UIKit

/// Firewood: rounds to split on the chopping block while an agent works.
/// A tap swings the axe; a round takes one to three blows, by its wood and
/// its knots, then falls apart in two and the next one is set up. The yard,
/// the block, the axe, the rounds and their halves are photographs keyed
/// out of a flat green (`AgentGames/`).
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
    nonisolated static let rounds = 8

    nonisolated(unsafe) static let yard = image("yard")
    nonisolated(unsafe) static let stump = image("stump")
    nonisolated(unsafe) static let axe = image("axe")
    nonisolated(unsafe) static let logs = (0..<rounds).map { image("log\($0)") }
    /// Left and right half of each round.
    nonisolated(unsafe) static let halves = (0..<rounds).map { (image("half\(2 * $0)"), image("half\(2 * $0 + 1)")) }

    /// Touches them all, so the first swing doesn't wait on the disk.
    nonisolated static func warm() { _ = (yard, stump, axe, logs, halves) }

    nonisolated private static func image(_ name: String, _ ext: String = "webp") -> CGImage? {
        guard let url = Bundle.main.url(forResource: name, withExtension: ext, subdirectory: "AgentGames") else { return nil }
        return UIImage(contentsOfFile: url.path)?.preparingForDisplay()?.cgImage
    }
}

final class FirewoodView: UIView {
    /// Where the pile is: the round on the block, how many blows it has
    /// had, and how many have been split.
    struct Saved: Codable {
        var log: Int
        var hits: Int
        var split: Int
    }

    static let savedKey = "agentGames.firewood.state"
    /// Blows each round takes: oak, birch, pine, beech, ash, birch, resinous
    /// pine, knotted oak.
    static let toughness = [2, 1, 1, 1, 2, 1, 2, 3]

    var sound: PopSound?
    var onCount: ((Int) -> Void)? { didSet { onCount?(state.split) } }
    var onSplit: (() -> Void)?

    private var state: Saved
    private let yard = CALayer()
    private let shade = CALayer()
    private let stumpShadow = CAGradientLayer()
    private let stump = CALayer()
    private let logShadow = CAGradientLayer()
    private let log = CALayer()
    private let crack = CAShapeLayer()
    private let axe = CALayer()
    private var pieces: [Piece] = []
    private var link: CADisplayLink?
    private var last: CFTimeInterval = 0
    private var swinging = false
    private var queued = false
    private var settingUp = false
    private let thud = UIImpactFeedbackGenerator(style: .heavy)
    private let snap = UIImpactFeedbackGenerator(style: .rigid)
    private let knock = UIImpactFeedbackGenerator(style: .light)

    /// Scene geometry, from the last layout.
    private var logFrame: CGRect = .zero
    private var strike: CGPoint = .zero

    private struct Piece {
        let layer: CALayer
        var v: CGVector
        var spin: CGFloat
        var angle: CGFloat
        /// The ground it lands on, and the angle it comes to lie at.
        var floor: CGFloat
        var lie: CGFloat
        var landed: CFTimeInterval?
    }

    /// The axe's photo: where its edge and its grip are, as fractions.
    private static let blade = CGPoint(x: 0.118, y: 0.979)
    private static let grip = CGPoint(x: 0.969, y: 0.392)
    /// Raised and ready; drawn back; in the wood.
    private static let rest: CGFloat = 0.62
    private static let windUp: CGFloat = 1.02

    init() {
        let saved = UserDefaults.standard.data(forKey: Self.savedKey).flatMap { try? JSONDecoder().decode(Saved.self, from: $0) }
        state = saved.map { Saved(log: min(max($0.log, 0), FirewoodArt.rounds - 1), hits: max($0.hits, 0), split: max($0.split, 0)) }
            ?? Saved(log: Int.random(in: 0..<FirewoodArt.rounds), hits: 0, split: 0)
        super.init(frame: .zero)
        clipsToBounds = true
        yard.contentsGravity = .resizeAspectFill
        yard.masksToBounds = true
        for g in [stumpShadow, logShadow] {
            g.type = .radial
            g.colors = [UIColor(white: 0, alpha: 0.5).cgColor, UIColor(white: 0, alpha: 0).cgColor]
            g.startPoint = CGPoint(x: 0.5, y: 0.5)
            g.endPoint = CGPoint(x: 1, y: 1)
        }
        crack.fillColor = nil
        crack.strokeColor = UIColor(red: 0.16, green: 0.10, blue: 0.06, alpha: 0.85).cgColor
        crack.lineWidth = 1.6
        crack.lineJoin = .round
        crack.lineCap = .round
        axe.anchorPoint = Self.grip
        for l in [yard, shade, stumpShadow, stump, logShadow, log, axe] { layer.addSublayer(l) }
        log.addSublayer(crack)
        for l in [yard, shade, stumpShadow, stump, logShadow, log, crack, axe] {
            l.actions = ["contents": NSNull(), "position": NSNull(), "bounds": NSNull(), "transform": NSNull(), "path": NSNull(), "opacity": NSNull()]
        }
        yard.contents = FirewoodArt.yard
        stump.contents = FirewoodArt.stump
        axe.contents = FirewoodArt.axe
        let tap = UITapGestureRecognizer(target: self, action: #selector(swing))
        addGestureRecognizer(tap)
        registerForTraitChanges([UITraitUserInterfaceStyle.self]) { (self: FirewoodView, _: UITraitCollection) in self.paintShade() }
        isAccessibilityElement = true
        accessibilityTraits = [.allowsDirectInteraction, .button]
        accessibilityLabel = String(localized: "Firewood")
    }

    required init?(coder: NSCoder) { fatalError() }

    override func layoutSubviews() {
        super.layoutSubviews()
        guard bounds.width > 0, bounds.height > 0, !swinging else { return }
        let W = bounds.width, H = bounds.height, scale = traitCollection.displayScale
        for l in [yard, shade, stump, log, crack, axe] { l.contentsScale = scale }
        yard.frame = bounds
        shade.frame = bounds
        paintShade()

        // The block stands on the ground near the bottom.
        let sw = min(W * 0.64, H * 0.36 * 720 / 628), sh = sw * 628 / 720
        stump.frame = CGRect(x: (W - sw) / 2, y: H - sh - H * 0.05, width: sw, height: sh)
        stumpShadow.frame = CGRect(x: stump.frame.minX - sw * 0.06, y: stump.frame.maxY - sh * 0.16, width: sw * 1.12, height: sh * 0.3)

        // The round sits in the middle of the block's top.
        let face = stump.frame.minY + sh * 0.18
        let lw = sw * 0.54
        placeLog(width: lw, base: face)
        logShadow.frame = CGRect(x: logFrame.midX - lw * 0.62, y: face - lw * 0.13, width: lw * 1.24, height: lw * 0.34)

        // The axe: its grip off the right edge, its edge on the round's top.
        let aw = W * 0.82, ah = aw * 328 / 976
        axe.bounds = CGRect(x: 0, y: 0, width: aw, height: ah)
        axe.position = CGPoint(x: strike.x + (Self.grip.x - Self.blade.x) * aw, y: strike.y + (Self.grip.y - Self.blade.y) * ah)
        axe.setAffineTransform(CGAffineTransform(rotationAngle: Self.rest))
        onCount?(state.split)
    }

    private func placeLog(width lw: CGFloat, base: CGFloat) {
        guard let img = FirewoodArt.logs[state.log] else { return }
        let lh = lw * CGFloat(img.height) / CGFloat(img.width)
        logFrame = CGRect(x: (bounds.width - lw) / 2, y: base - lh * 0.87, width: lw, height: lh)
        log.contents = img
        log.frame = logFrame
        log.opacity = 1
        log.setAffineTransform(.identity)
        strike = CGPoint(x: logFrame.midX, y: logFrame.minY + lh * 0.12)
        drawCrack()
    }

    private func paintShade() {
        let dark = traitCollection.userInterfaceStyle == .dark
        shade.backgroundColor = UIColor(white: 0, alpha: dark ? 0.5 : 0.08).cgColor
    }

    /// The split running down from the top, longer with each blow.
    private func drawCrack() {
        let need = Self.toughness[state.log]
        guard state.hits > 0, state.hits < need else { crack.path = nil; return }
        let w = logFrame.width, h = logFrame.height
        let reach = h * (0.12 + 0.5 * CGFloat(state.hits) / CGFloat(need))
        var g = SeededRandom(seed: UInt64(state.log * 31 + state.split * 7 + 1))
        let p = UIBezierPath()
        var y = h * 0.12, x = w / 2
        p.move(to: CGPoint(x: x, y: y))
        while y < reach {
            y += h * 0.035
            x = w / 2 + (CGFloat(g.next()) - 0.5) * w * 0.05
            p.addLine(to: CGPoint(x: x, y: min(y, reach)))
        }
        crack.frame = CGRect(x: 0, y: 0, width: w, height: h)
        crack.path = p.cgPath
    }

    // MARK: Blows

    @objc private func swing() {
        guard bounds.width > 0 else { return }
        if swinging || settingUp { queued = true; return }
        swinging = true
        sound?.prime()
        thud.prepare()
        let still = UIAccessibility.isReduceMotionEnabled
        let a = CAKeyframeAnimation(keyPath: "transform.rotation.z")
        a.values = [Self.rest, Self.windUp, 0]
        a.keyTimes = [0, 0.42, 1]
        // Drawn back easing out, then falling onto the wood ever faster.
        a.timingFunctions = [CAMediaTimingFunction(controlPoints: 0.23, 1, 0.32, 1), CAMediaTimingFunction(controlPoints: 0.55, 0, 0.9, 0.6)]
        a.duration = still ? 0.12 : 0.27
        axe.setAffineTransform(.identity)
        CATransaction.begin()
        CATransaction.setCompletionBlock { [weak self] in self?.blow() }
        axe.add(a, forKey: "swing")
        CATransaction.commit()
    }

    private func blow() {
        state.hits += 1
        let need = Self.toughness[state.log]
        chips(count: state.hits >= need ? 9 : 5)
        if state.hits >= need {
            split()
        } else {
            sound?.chop()
            thud.impactOccurred(intensity: 0.9)
            drawCrack()
            // The round shudders on the block.
            let j = CAKeyframeAnimation(keyPath: "position.y")
            j.values = [log.position.y, log.position.y + 2.5, log.position.y]
            j.duration = 0.14
            log.add(j, forKey: "jolt")
            save()
            lift(after: 0.16)
        }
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
            if self.queued { self.queued = false; self.swing() }
        }
        axe.add(up, forKey: "lift")
        CATransaction.commit()
    }

    private func split() {
        sound?.split()
        snap.impactOccurred(intensity: 1)
        thud.impactOccurred(intensity: 1)
        let (left, right) = FirewoodArt.halves[state.log]
        let s = logFrame.width / CGFloat(FirewoodArt.logs[state.log]?.width ?? 352)
        let still = UIAccessibility.isReduceMotionEnabled
        for (img, side) in [(left, -1.0), (right, 1.0)] {
            guard let img else { continue }
            let l = CALayer()
            l.contents = img
            l.contentsScale = traitCollection.displayScale
            l.actions = ["position": NSNull(), "transform": NSNull(), "opacity": NSNull()]
            let w = CGFloat(img.width) * s, h = CGFloat(img.height) * s
            let x = side < 0 ? logFrame.minX : logFrame.maxX - w
            l.frame = CGRect(x: x, y: logFrame.maxY - h, width: w, height: h)
            // Turn about the foot, so a half topples off the block.
            l.anchorPoint = CGPoint(x: side < 0 ? 0.2 : 0.8, y: 0.95)
            l.position = CGPoint(x: x + w * l.anchorPoint.x, y: logFrame.maxY - h * 0.05)
            layer.insertSublayer(l, below: axe)
            let v = still ? CGVector(dx: 0, dy: 0) : CGVector(dx: side * .random(in: 270...320), dy: -.random(in: 470...540))
            // Tossed off the block and out of the yard to either side; the
            // ground is only there if one falls short.
            pieces.append(Piece(layer: l, v: v, spin: still ? 0 : CGFloat(side) * .random(in: 3.2...4.6), angle: 0,
                                floor: stump.frame.maxY - stump.frame.height * 0.04 + .random(in: -4...8),
                                lie: CGFloat(side) * .pi / 2 * .random(in: 0.92...1.0), landed: nil))
        }
        log.opacity = 0
        crack.path = nil
        logShadow.opacity = 0
        state.split += 1
        state.hits = 0
        var next = Int.random(in: 0..<(FirewoodArt.rounds - 1))
        if next >= state.log { next += 1 }
        state.log = next
        save()
        onSplit?()
        onCount?(state.split)
        run()
        settingUp = true
        // Nothing left to stop it: the blade carries on into the block.
        let reach = axe.bounds.width * (Self.grip.x - Self.blade.x)
        let drop = stump.frame.minY + stump.frame.height * 0.1 - strike.y
        let through = -asin(min(0.9, max(0, drop) / max(reach, 1)))
        let follow = CABasicAnimation(keyPath: "transform.rotation.z")
        follow.fromValue = 0
        follow.toValue = through
        follow.duration = still ? 0 : 0.07
        follow.timingFunction = CAMediaTimingFunction(controlPoints: 0.23, 1, 0.32, 1)
        axe.setAffineTransform(CGAffineTransform(rotationAngle: through))
        axe.add(follow, forKey: "follow")
        lift(after: 0.24, from: through)
        Task { @MainActor [weak self] in
            try? await Task.sleep(for: .milliseconds(still ? 250 : 520))
            self?.setUp()
        }
    }

    /// The next round is put on the block: it drops on, rocks and settles.
    private func setUp() {
        placeLog(width: logFrame.width, base: logFrame.minY + logFrame.height * 0.87)
        logShadow.opacity = 1
        if UIAccessibility.isReduceMotionEnabled {
            log.opacity = 0
            log.opacity = 1
            let f = CABasicAnimation(keyPath: "opacity")
            f.fromValue = 0
            f.duration = 0.2
            log.add(f, forKey: "in")
            settingUp = false
            return
        }
        let drop = CASpringAnimation(keyPath: "position.y")
        drop.fromValue = log.position.y - logFrame.height * 0.9
        drop.toValue = log.position.y
        drop.mass = 1
        drop.stiffness = 520
        drop.damping = 18
        drop.initialVelocity = 0
        drop.duration = drop.settlingDuration
        let fade = CABasicAnimation(keyPath: "opacity")
        fade.fromValue = 0
        fade.duration = 0.08
        log.add(drop, forKey: "drop")
        log.add(fade, forKey: "fade")
        Task { @MainActor [weak self] in
            try? await Task.sleep(for: .milliseconds(150))
            guard let self else { return }
            self.sound?.knock()
            self.knock.impactOccurred(intensity: 0.6)
            self.settingUp = false
            if self.queued, !self.swinging { self.queued = false; self.swing() }
        }
    }

    /// Splinters off the blow.
    private func chips(count: Int) {
        guard !UIAccessibility.isReduceMotionEnabled else { return }
        for _ in 0..<count {
            let l = CALayer()
            let w = CGFloat.random(in: 2...5), h = CGFloat.random(in: 5...11)
            l.bounds = CGRect(x: 0, y: 0, width: w, height: h)
            l.cornerRadius = 1
            let tone = CGFloat.random(in: 0.72...0.92)
            l.backgroundColor = UIColor(red: tone, green: tone * 0.82, blue: tone * 0.6, alpha: 1).cgColor
            l.position = CGPoint(x: strike.x + .random(in: -6...6), y: strike.y + 2)
            l.actions = ["position": NSNull(), "transform": NSNull(), "opacity": NSNull()]
            layer.insertSublayer(l, below: axe)
            let dir: CGFloat = Bool.random() ? 1 : -1
            let angle = CGFloat.random(in: 0...6)
            pieces.append(Piece(layer: l, v: CGVector(dx: dir * .random(in: 60...220), dy: -.random(in: 160...420)),
                                spin: .random(in: -14...14), angle: angle,
                                floor: stump.frame.maxY + .random(in: -6...26), lie: angle, landed: nil))
        }
        run()
    }

    // MARK: Frames

    private func run() {
        guard link == nil else { return }
        last = CACurrentMediaTime()
        let l = CADisplayLink(target: self, selector: #selector(tick))
        l.add(to: .main, forMode: .common)
        link = l
    }

    @objc private func tick() {
        let now = CACurrentMediaTime(), dt = CGFloat(min(now - last, 1.0 / 30))
        last = now
        let still = UIAccessibility.isReduceMotionEnabled
        for i in pieces.indices.reversed() {
            var p = pieces[i]
            if still {
                p.layer.opacity -= Float(dt * 4)
            } else if let landed = p.landed {
                // Rocks over onto its resting side, lies a moment, goes.
                p.angle += (p.lie - p.angle) * min(1, dt * 14)
                p.layer.setAffineTransform(CGAffineTransform(rotationAngle: p.angle))
                if now - landed > 0.9 { p.layer.opacity -= Float(dt * 3) }
            } else {
                p.v.dy += 2100 * dt
                p.layer.position.x += p.v.dx * dt
                p.layer.position.y += p.v.dy * dt
                p.angle += p.spin * dt
                if p.layer.position.y >= p.floor {
                    p.layer.position.y = p.floor
                    if p.v.dy > 260 {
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
            pieces[i] = p
            let gone = p.layer.opacity <= 0 || p.layer.frame.minY > bounds.height || p.layer.frame.maxX < 0 || p.layer.frame.minX > bounds.width
            if gone {
                p.layer.removeFromSuperlayer()
                pieces.remove(at: i)
            }
        }
        if pieces.isEmpty {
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
            for p in pieces { p.layer.removeFromSuperlayer() }
            pieces = []
        }
    }

    #if DEBUG
    /// ALMA_DEV_FIREWOOD=swing: one blow a little after it opens, for a
    /// still; =loop: a blow every second, for a recording.
    override func didMoveToWindow() {
        super.didMoveToWindow()
        let dev = ProcessInfo.processInfo.environment["ALMA_DEV_FIREWOOD"] ?? ""
        guard window != nil, dev.contains("swing") || dev.contains("loop") else { return }
        Task { @MainActor [weak self] in
            try? await Task.sleep(for: .seconds(1.5))
            repeat {
                guard let self, self.window != nil else { return }
                self.swing()
                try? await Task.sleep(for: .seconds(1))
            } while dev.contains("loop")
        }
    }
    #endif
}
