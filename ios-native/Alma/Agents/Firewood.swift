import SceneKit
import SwiftUI
import UIKit

/// Firewood: rounds to split on the chopping block while an agent works.
/// The block is seen from in front and above. Dragging sideways turns the
/// wood on the block; a tap brings the axe down there, its edge pointing
/// away from you, and the blade goes right through whatever it falls on —
/// a cut from front to back. The pieces stay standing where they parted,
/// so every cut stays in the wood: blow after blow lays slots side by side,
/// and turning the wood crosses them. A piece cut down to firewood size
/// topples off the block and lands in the yard with the rest; once the
/// block is bare the next round is set up.
///
/// The wood is real 3D (SceneKit, drawn on the GPU): every piece is a
/// prism cut from the round, wrapped in photographs of its wood (end grain,
/// bark, a split face, `AgentGames/fw-*`), lit by the sun and casting its
/// shadow on the block. The yard and the block behind it are photographs,
/// and the camera is fitted to the block's top.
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
    /// A round's sawn end, seen square on, bark ring and all.
    nonisolated(unsafe) static let ends = woods.map { image("fw-end-\($0)") }
    /// Its bark, laid flat; the strip goes half way round and repeats.
    nonisolated(unsafe) static let barks = woods.map { image("fw-bark-\($0)") }
    /// A face split along the grain, fibres running up and down.
    nonisolated(unsafe) static let split = image("fw-split")

    /// Touches them all, so the first swing doesn't wait on the disk.
    nonisolated static func warm() { _ = (ground, block, ends, barks, split) }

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

    static func round(sides: Int = 64) -> FirewoodPiece {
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

    /// Its narrowest width, across any of its edges.
    var width: CGFloat {
        var best = CGFloat.infinity
        for i in pts.indices {
            let a = pts[i], b = pts[(i + 1) % pts.count]
            let l = hypot(b.x - a.x, b.y - a.y)
            guard l > 1e-6 else { continue }
            var far: CGFloat = 0
            for p in pts {
                let cross: CGFloat = (b.x - a.x) * (p.y - a.y) - (b.y - a.y) * (p.x - a.x)
                far = max(far, abs(cross) / l)
            }
            best = min(best, far)
        }
        return best
    }

    /// Whether it's firewood: too small or thin to stand on its end.
    var falls: Bool { area <= FirewoodView.done * FirewoodPiece.wholeArea || width < FirewoodView.thin }

    /// The middle of its corners, offset not included.
    var center: CGPoint {
        let n = CGFloat(max(pts.count, 1))
        return CGPoint(x: pts.reduce(0) { $0 + $1.x } / n, y: pts.reduce(0) { $0 + $1.y } / n)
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

final class FirewoodView: UIView, UIGestureRecognizerDelegate, SCNPhysicsContactDelegate {
    /// The wood on the block as it was left, and the count.
    struct Saved: Codable {
        var wood: Int
        var turn: CGFloat
        var pieces: [FirewoodPiece]
        var split: Int
        var taught: Bool?
    }

    static let savedKey = "agentGames.firewood.pile"
    /// The count from before the wood could be turned.
    static let oldKey = "agentGames.firewood.state"
    /// What the fresh split face of each looks like over the photo.
    static let tints: [UIColor] = [
        UIColor(red: 0.95, green: 0.80, blue: 0.62, alpha: 1),
        UIColor(red: 1.00, green: 0.97, blue: 0.90, alpha: 1),
        UIColor(red: 1.00, green: 0.90, blue: 0.70, alpha: 1),
        UIColor(red: 0.98, green: 0.94, blue: 0.85, alpha: 1),
    ]
    /// A round's height, in its radii.
    static let tall: CGFloat = 1.8
    /// A piece this small (of a whole round), or this thin, can't stand
    /// and topples off: firewood.
    static let done: CGFloat = 0.06
    static let thin: CGFloat = 0.2
    /// A cut that would take off less than this doesn't bite.
    static let sliver: CGFloat = 0.03
    /// How far a cut pushes each side away from the blade, in radii.
    static let gap: CGFloat = 0.045
    /// The most split wood left lying in the yard.
    static let keep = 16

    /// The block's photo: its height for its width, where the middle of its
    /// top is and the top's half-height, as fractions of the width.
    private static let blockAspect: CGFloat = 1112.0 / 1294.0
    private static let blockMid: CGFloat = 0.360
    /// The block's top, in round radii, and how tall its side is.
    private static let blockRadius: Float = 1 / 0.62
    private static let blockHeight: Float = 0.62
    /// How far the camera looks down: a circle on the block's top is
    /// squashed to this, as in the photo.
    private static let tilt: CGFloat = 0.723
    private static let distance: Float = 16
    /// The axe: its haft, and how high the head is drawn back.
    private static let haft: Float = 3.4
    private static let raised: Float = 0.55

    var sound: PopSound?
    var onCount: ((Int) -> Void)? { didSet { onCount?(state.split) } }
    var onSplit: (() -> Void)?

    private var state: Saved
    private let ground = CALayer()
    private let shade = CALayer()
    private let blockShadow = CAGradientLayer()
    private let block = CALayer()
    private let scnView = SCNView(frame: .zero, options: [SCNView.Option.preferredRenderingAPI.rawValue: SCNRenderingAPI.metal.rawValue])
    private let scene = SCNScene()
    private let camera = SCNNode()
    /// The wood standing on the block, turned as one.
    private let wood = SCNNode()
    private var pieceNodes: [SCNNode] = []
    /// Offsets the pieces are drawn at, easing to where they were knocked.
    private var shown: [CGPoint] = []
    /// Split wood off the block, oldest first.
    private var thrown: [SCNNode] = []
    private var lastClatter: CFTimeInterval = 0
    private let axe = SCNNode()
    private let overlay = CALayer()
    private let hint = UILabel()
    private let hintBox = UIView()
    /** The game this one follows, credited in the corner. */
    private let credit = UIButton(type: .system)
    static let original = URL(string: "https://screen.toys/firewood/")!
    private var materials: [Int: [SCNMaterial]] = [:]
    private var sprites: [Sprite] = []
    private var link: CADisplayLink?
    private var last: CFTimeInterval = 0
    private var busyUntil: CFTimeInterval = 0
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

    /// The block's top on screen, from the last layout.
    private var blockMid = CGPoint.zero
    private var radius: CGFloat = 0

    private struct Sprite {
        let layer: CALayer
        var v: CGVector
        var spin: CGFloat
        var angle: CGFloat
        var floor: CGFloat
        var landed: CFTimeInterval?
    }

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
        for l in [ground, shade, blockShadow, block] { layer.addSublayer(l) }
        for l in [ground, shade, blockShadow, block, overlay] {
            l.actions = ["contents": NSNull(), "position": NSNull(), "bounds": NSNull(), "transform": NSNull(), "opacity": NSNull()]
        }
        ground.contents = FirewoodArt.ground
        block.contents = FirewoodArt.block

        scnView.backgroundColor = .clear
        scnView.isOpaque = false
        scnView.antialiasingMode = .multisampling4X
        scnView.isUserInteractionEnabled = false
        scnView.scene = scene
        scnView.pointOfView = camera
        scnView.isPlaying = false
        addSubview(scnView)
        overlay.masksToBounds = false
        layer.addSublayer(overlay)
        buildScene()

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

        var look = UIButton.Configuration.plain()
        look.attributedTitle = AttributedString(String(localized: "Inspired by Firewood by shapiro500"), attributes: AttributeContainer([
            .font: UIFont.preferredFont(forTextStyle: .caption2), .foregroundColor: UIColor(white: 1, alpha: 0.78),
        ]))
        look.contentInsets = NSDirectionalEdgeInsets(top: 4, leading: 9, bottom: 4, trailing: 9)
        look.background.backgroundColor = UIColor(white: 0, alpha: 0.3)
        look.background.cornerRadius = 100
        credit.configuration = look
        credit.addAction(UIAction { _ in UIApplication.shared.open(FirewoodView.original) }, for: .primaryActionTriggered)
        addSubview(credit)

        let tap = UITapGestureRecognizer(target: self, action: #selector(tapped(_:)))
        addGestureRecognizer(tap)
        let pan = UIPanGestureRecognizer(target: self, action: #selector(panned(_:)))
        pan.delegate = self
        addGestureRecognizer(pan)
        registerForTraitChanges([UITraitUserInterfaceStyle.self]) { (self: FirewoodView, _: UITraitCollection) in self.paintShade() }
        isAccessibilityElement = true
        accessibilityTraits = [.allowsDirectInteraction, .button]
        accessibilityLabel = String(localized: "Firewood")
        accessibilityCustomActions = [UIAccessibilityCustomAction(name: String(localized: "Inspired by Firewood by shapiro500")) { _ in
            UIApplication.shared.open(FirewoodView.original)
            return true
        }]
    }

    required init?(coder: NSCoder) { fatalError() }

    private static func load() -> Saved {
        let d = UserDefaults.standard
        if let data = d.data(forKey: savedKey), var s = try? JSONDecoder().decode(Saved.self, from: data) {
            s.wood = min(max(s.wood, 0), FirewoodArt.woods.count - 1)
            s.split = max(s.split, 0)
            s.pieces = s.pieces.filter { $0.pts.count >= 3 && $0.pts.count == $0.bark.count }
            if s.pieces.isEmpty { s.pieces = [.round()] }
            #if DEBUG
            // ALMA_DEV_FIREWOOD=fresh: a whole round of pine, square on,
            // the count kept — for a test that aims at the middle.
            if ProcessInfo.processInfo.environment["ALMA_DEV_FIREWOOD"]?.contains("fresh") == true {
                s.wood = 2; s.turn = 0; s.pieces = [.round()]
            }
            #endif
            return s
        }
        // Rounds split before the wood could be turned still count.
        struct Old: Codable { var split: Int }
        let old = d.data(forKey: oldKey).flatMap { try? JSONDecoder().decode(Old.self, from: $0) }?.split ?? 0
        return Saved(wood: .random(in: 0..<FirewoodArt.woods.count), turn: .random(in: 0..<(2 * .pi)),
                     pieces: [.round()], split: max(old, 0), taught: nil)
    }

    // MARK: Scene

    private func buildScene() {
        scene.background.contents = UIColor.clear
        scene.physicsWorld.gravity = SCNVector3(0, -26, 0)
        scene.physicsWorld.contactDelegate = self

        let cam = SCNCamera()
        cam.zNear = 4
        cam.zFar = 40
        camera.camera = cam
        let elevation = asin(Float(Self.tilt))
        camera.position = SCNVector3(0, Self.distance * sin(elevation), Self.distance * cos(elevation))
        camera.look(at: SCNVector3(0, 0, 0), up: SCNVector3(0, 1, 0), localFront: SCNVector3(0, 0, -1))
        scene.rootNode.addChildNode(camera)

        // Sun from the left, high and a little in front.
        let sun = SCNLight()
        sun.type = .directional
        sun.intensity = 900
        sun.color = UIColor(red: 1, green: 0.96, blue: 0.9, alpha: 1)
        sun.castsShadow = true
        sun.shadowMapSize = CGSize(width: 2048, height: 2048)
        sun.shadowSampleCount = 8
        sun.shadowRadius = 2.5
        sun.shadowColor = UIColor(white: 0, alpha: 0.55)
        sun.orthographicScale = 6
        sun.zNear = 1
        sun.zFar = 30
        let sunNode = SCNNode()
        sunNode.light = sun
        sunNode.position = SCNVector3(-7, 11, 5)
        sunNode.look(at: SCNVector3(0, 0, 0), up: SCNVector3(0, 1, 0), localFront: SCNVector3(0, 0, -1))
        scene.rootNode.addChildNode(sunNode)
        let sky = SCNLight()
        sky.type = .ambient
        sky.intensity = 430
        sky.color = UIColor(red: 0.92, green: 0.95, blue: 1, alpha: 1)
        let skyNode = SCNNode()
        skyNode.light = sky
        scene.rootNode.addChildNode(skyNode)

        // The block: drawn by its photo, here only to take shadows, hide
        // what goes behind it and stop what falls on it.
        let catcher = SCNMaterial()
        catcher.lightingModel = .shadowOnly
        let cyl = SCNCylinder(radius: CGFloat(Self.blockRadius), height: CGFloat(Self.blockHeight))
        cyl.radialSegmentCount = 64
        cyl.materials = [catcher]
        let blockNode = SCNNode(geometry: cyl)
        blockNode.position = SCNVector3(0, -Self.blockHeight / 2, 0)
        blockNode.renderingOrder = -10
        blockNode.physicsBody = SCNPhysicsBody(type: .static, shape: SCNPhysicsShape(geometry: cyl))
        blockNode.physicsBody?.friction = 0.8
        blockNode.physicsBody?.restitution = 0.15
        blockNode.name = "block"
        scene.rootNode.addChildNode(blockNode)

        // The yard's ground, under its photo.
        let floor = SCNFloor()
        floor.reflectivity = 0
        floor.materials = [catcher]
        let floorNode = SCNNode(geometry: floor)
        floorNode.position = SCNVector3(0, -Self.blockHeight, 0)
        floorNode.physicsBody = SCNPhysicsBody(type: .static, shape: nil)
        floorNode.physicsBody?.friction = 0.9
        floorNode.physicsBody?.restitution = 0.12
        floorNode.name = "ground"
        scene.rootNode.addChildNode(floorNode)

        scene.rootNode.addChildNode(wood)
        wood.eulerAngles.y = Float(-state.turn)
        rebuildWood()

        buildAxe()
        scene.rootNode.addChildNode(axe)
    }

    /// The end grain, bark and split face of one wood.
    private func material(_ w: Int) -> [SCNMaterial] {
        if let m = materials[w] { return m }
        func make(_ image: CGImage?) -> SCNMaterial {
            let m = SCNMaterial()
            m.lightingModel = .lambert
            m.diffuse.contents = image
            m.diffuse.wrapS = .repeat
            m.diffuse.wrapT = .repeat
            m.diffuse.mipFilter = .linear
            return m
        }
        let end = make(FirewoodArt.ends[w])
        let bark = make(FirewoodArt.barks[w])
        let split = make(FirewoodArt.split)
        split.multiply.contents = Self.tints[w]
        let m = [end, bark, split]
        materials[w] = m
        return m
    }

    /// A piece as a prism the height of the round, its corners about its
    /// own middle (so it tumbles about it).
    private func geometry(_ piece: FirewoodPiece) -> SCNGeometry {
        let h = Float(Self.tall), mid = piece.center
        var pos: [SCNVector3] = [], nor: [SCNVector3] = [], uv: [CGPoint] = []
        var ends: [Int32] = [], barks: [Int32] = [], splits: [Int32] = []
        func vert(_ p: CGPoint, _ y: Float, _ n: SCNVector3, _ t: CGPoint) -> Int32 {
            pos.append(SCNVector3(Float(p.x - mid.x), y - h / 2, Float(p.y - mid.y)))
            nor.append(n)
            uv.append(t)
            return Int32(pos.count - 1)
        }
        /// A triangle, wound to face out.
        func tri(_ a: Int32, _ b: Int32, _ c: Int32, out: SCNVector3, into list: inout [Int32]) {
            let pa = pos[Int(a)], pb = pos[Int(b)], pc = pos[Int(c)]
            let u = SCNVector3(pb.x - pa.x, pb.y - pa.y, pb.z - pa.z), v = SCNVector3(pc.x - pa.x, pc.y - pa.y, pc.z - pa.z)
            let cr = SCNVector3(u.y * v.z - u.z * v.y, u.z * v.x - u.x * v.z, u.x * v.y - u.y * v.x)
            if cr.x * out.x + cr.y * out.y + cr.z * out.z >= 0 { list += [a, b, c] } else { list += [a, c, b] }
        }
        let pts = piece.pts, n = pts.count
        // The sawn ends, top and bottom.
        for (y, ny) in [(h, Float(1)), (Float(0), Float(-1))] {
            let up = SCNVector3(0, ny, 0)
            let idx = pts.map { vert($0, y, up, CGPoint(x: ($0.x + 1) / 2, y: ($0.y + 1) / 2)) }
            for i in 1..<(n - 1) { tri(idx[0], idx[i], idx[i + 1], out: up, into: &ends) }
        }
        // The sides: bark round the outside, split faces where it was cut.
        let barkW = CGFloat(FirewoodArt.barks[state.wood]?.width ?? 1024), barkH = CGFloat(FirewoodArt.barks[state.wood]?.height ?? 512)
        let splitW = CGFloat(FirewoodArt.split?.width ?? 768), splitH = CGFloat(FirewoodArt.split?.height ?? 512)
        for i in 0..<n {
            let j = (i + 1) % n
            let a = pts[i], b = pts[j]
            let e = CGPoint(x: b.x - a.x, y: b.y - a.y), len = hypot(e.x, e.y)
            guard len > 1e-6 else { continue }
            var fn = SCNVector3(Float(e.y / len), 0, Float(-e.x / len))
            let m = CGPoint(x: (a.x + b.x) / 2 - mid.x, y: (a.y + b.y) / 2 - mid.y)
            if Float(m.x) * fn.x + Float(m.y) * fn.z < 0 { fn = SCNVector3(-fn.x, 0, -fn.z) }
            if piece.bark[i] {
                // The strip covers half the way round; v runs down the side.
                let ta = atan2(a.y, a.x)
                var dt = atan2(b.y, b.x) - ta
                if dt > .pi { dt -= 2 * .pi } else if dt < -.pi { dt += 2 * .pi }
                let u0 = (ta + .pi) / .pi, u1 = u0 + dt / .pi
                let vh = CGFloat(h) * (barkW / .pi) / barkH
                func radial(_ p: CGPoint) -> SCNVector3 {
                    let l = max(hypot(p.x, p.y), 1e-6)
                    return SCNVector3(Float(p.x / l), 0, Float(p.y / l))
                }
                let q = [vert(a, h, radial(a), CGPoint(x: u0, y: 0)), vert(b, h, radial(b), CGPoint(x: u1, y: 0)),
                         vert(b, 0, radial(b), CGPoint(x: u1, y: vh)), vert(a, 0, radial(a), CGPoint(x: u0, y: vh))]
                tri(q[0], q[1], q[2], out: fn, into: &barks)
                tri(q[0], q[2], q[3], out: fn, into: &barks)
            } else {
                // Fibres up and down; along the face from where the line
                // crosses the middle, so neighbours line up.
                let along = (a.x * e.x + a.y * e.y) / len
                let k = splitH / (CGFloat(h) * splitW)
                let u0 = (along + 2) * k, u1 = u0 + len * k
                let q = [vert(a, h, fn, CGPoint(x: u0, y: 0)), vert(b, h, fn, CGPoint(x: u1, y: 0)),
                         vert(b, 0, fn, CGPoint(x: u1, y: 1)), vert(a, 0, fn, CGPoint(x: u0, y: 1))]
                tri(q[0], q[1], q[2], out: fn, into: &splits)
                tri(q[0], q[2], q[3], out: fn, into: &splits)
            }
        }
        let sources = [SCNGeometrySource(vertices: pos), SCNGeometrySource(normals: nor), SCNGeometrySource(textureCoordinates: uv)]
        let elements = [ends, barks, splits].map { SCNGeometryElement(indices: $0.isEmpty ? [0, 0, 0] : $0, primitiveType: .triangles) }
        let g = SCNGeometry(sources: sources, elements: elements)
        g.materials = material(state.wood)
        return g
    }

    private func pieceNode(_ piece: FirewoodPiece, shown off: CGPoint) -> SCNNode {
        let node = SCNNode(geometry: geometry(piece))
        node.castsShadow = true
        place(node, piece, off)
        return node
    }

    private func place(_ node: SCNNode, _ piece: FirewoodPiece, _ off: CGPoint) {
        let c = piece.center
        node.position = SCNVector3(Float(c.x + off.x), Float(Self.tall) / 2, Float(c.y + off.y))
    }

    private func rebuildWood() {
        pieceNodes.forEach { $0.removeFromParentNode() }
        pieceNodes = zip(state.pieces, shown).map { pieceNode($0, shown: $1) }
        pieceNodes.forEach { wood.addChildNode($0) }
    }

    /// An axe from primitives: an ash haft and a forged head, its edge
    /// along the haft. The node is the hands; the head is out along -z.
    private func buildAxe() {
        let L = Self.haft
        let haftMat = SCNMaterial()
        haftMat.lightingModel = .blinn
        haftMat.diffuse.contents = FirewoodArt.split
        haftMat.multiply.contents = UIColor(red: 0.36, green: 0.25, blue: 0.17, alpha: 1)
        haftMat.specular.contents = UIColor(white: 0.3, alpha: 1)
        haftMat.shininess = 0.3
        let haft = SCNCylinder(radius: 0.055, height: CGFloat(L))
        haft.materials = [haftMat]
        let haftNode = SCNNode(geometry: haft)
        haftNode.eulerAngles.x = .pi / 2
        haftNode.position = SCNVector3(0, 0, -L / 2)
        axe.addChildNode(haftNode)

        // The head's profile: the eye round the haft, the bit flaring down
        // to a curved edge.
        let p = UIBezierPath()
        p.move(to: CGPoint(x: -0.17, y: 0.15))
        p.addLine(to: CGPoint(x: 0.17, y: 0.15))
        p.addLine(to: CGPoint(x: 0.14, y: -0.14))
        p.addQuadCurve(to: CGPoint(x: 0.33, y: -0.6), controlPoint: CGPoint(x: 0.16, y: -0.4))
        p.addQuadCurve(to: CGPoint(x: -0.25, y: -0.6), controlPoint: CGPoint(x: 0.04, y: -0.7))
        p.addQuadCurve(to: CGPoint(x: -0.13, y: -0.14), controlPoint: CGPoint(x: -0.13, y: -0.36))
        p.close()
        let head = SCNShape(path: p, extrusionDepth: 0.11)
        head.chamferRadius = 0.02
        let steel = SCNMaterial()
        steel.lightingModel = .blinn
        steel.diffuse.contents = UIColor(white: 0.2, alpha: 1)
        steel.specular.contents = UIColor(white: 0.85, alpha: 1)
        steel.shininess = 0.4
        head.materials = [steel]
        let headNode = SCNNode(geometry: head)
        // The profile's x runs out along the haft (-z), its depth across.
        headNode.eulerAngles.y = .pi / 2
        headNode.position = SCNVector3(0, 0, -L + 0.12)
        axe.addChildNode(headNode)
        axe.opacity = 0
        axe.isHidden = true
        axe.eulerAngles.x = Self.raised
        axe.enumerateHierarchy { n, _ in n.castsShadow = true }
    }

    /// Fits the camera to the block's photo: the block's middle lands on
    /// its top in the photo, a round radius is `radius` points across.
    private func fitCamera() {
        let W = Float(scnView.bounds.width), H = Float(scnView.bounds.height)
        guard W > 0, H > 0, radius > 0 else { return }
        let D = Self.distance, near: Float = 4, far: Float = 40
        let f = 2 * D * Float(radius) / H
        let nx = Float(blockMid.x) / W * 2 - 1, ny = 1 - Float(blockMid.y) / H * 2
        var m = SCNMatrix4()
        m.m11 = f * H / W
        m.m22 = f
        m.m31 = -nx
        m.m32 = -ny
        m.m33 = (far + near) / (near - far)
        m.m34 = -1
        m.m43 = 2 * far * near / (near - far)
        camera.camera?.projectionTransform = m
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        guard bounds.width > 0, bounds.height > 0 else { return }
        let W = bounds.width, H = bounds.height, scale = traitCollection.displayScale
        for l in [ground, shade, block] { l.contentsScale = scale }
        ground.frame = bounds
        shade.frame = bounds
        paintShade()

        // The block stands on the ground near the bottom.
        let bw = min(W * 0.94, H * 0.5 / Self.blockAspect), bh = bw * Self.blockAspect
        block.frame = CGRect(x: (W - bw) / 2, y: H - bh - H * 0.03, width: bw, height: bh)
        blockShadow.frame = CGRect(x: block.frame.minX - bw * 0.05, y: block.frame.maxY - bh * 0.24, width: bw * 1.1, height: bh * 0.36)
        blockMid = CGPoint(x: W / 2, y: block.frame.minY + bw * Self.blockMid)
        radius = bw / 2 / CGFloat(Self.blockRadius)
        scnView.frame = bounds
        overlay.frame = bounds
        fitCamera()

        let size = hint.sizeThatFits(CGSize(width: W - 48, height: 100))
        hintBox.frame = CGRect(x: (W - size.width - 24) / 2, y: 14, width: size.width + 24, height: size.height + 12)
        hint.frame = hintBox.bounds
        hintBox.layer.cornerRadius = hintBox.bounds.height / 2
        let cs = credit.sizeThatFits(CGSize(width: W - 24, height: 60))
        credit.frame = CGRect(x: 10, y: bounds.height - cs.height - 10, width: min(cs.width, W - 20), height: cs.height)
        onCount?(state.split)
    }

    private func paintShade() {
        let dark = traitCollection.userInterfaceStyle == .dark
        shade.backgroundColor = UIColor(white: 0, alpha: dark ? 0.45 : 0.06).cgColor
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
        wood.eulerAngles.y = Float(-state.turn)
        let n = Int((state.turn / (.pi / 6)).rounded(.down))
        if n != notch {
            notch = n
            let now = CACurrentMediaTime()
            if now - lastNotch > 0.06 {
                lastNotch = now
                tick.selectionChanged()
            }
        }
        run()
    }

    // MARK: Blows

    /// A point in the round's frame, as the wood is turned (world x, z).
    private func turned(_ v: CGPoint) -> CGPoint {
        let c = cos(state.turn), s = sin(state.turn)
        return CGPoint(x: v.x * c - v.y * s, y: v.x * s + v.y * c)
    }

    /// Where the tap's ray meets the level y.
    private func onLevel(_ p: CGPoint, y: Float) -> SCNVector3? {
        let a = scnView.unprojectPoint(SCNVector3(Float(p.x), Float(p.y), 0))
        let b = scnView.unprojectPoint(SCNVector3(Float(p.x), Float(p.y), 1))
        guard abs(b.y - a.y) > 1e-5 else { return nil }
        let t = (y - a.y) / (b.y - a.y)
        return SCNVector3(a.x + (b.x - a.x) * t, y, a.z + (b.z - a.z) * t)
    }

    /// What a tap sends the axe onto.
    private struct Aim {
        /// The blade's plane, world x.
        var x: CGFloat
        /// Where the edge bites, world.
        var strike: SCNVector3
        /// The pieces it goes through, and the two each one leaves.
        var cuts: [(Int, FirewoodPiece, FirewoodPiece)]
        /// It falls on wood but only shaves it.
        var glances: Bool
    }

    private func aim(_ p: CGPoint) -> Aim {
        let top = Float(Self.tall)
        let x = CGFloat(onLevel(p, y: top)?.x ?? 0)
        let c = cos(state.turn), s = sin(state.turn)
        let n = CGPoint(x: c, y: -s)
        var cuts: [(Int, FirewoodPiece, FirewoodPiece)] = []
        var near: CGFloat = -.infinity, far: CGFloat = .infinity, any = false
        for (i, piece) in state.pieces.enumerated() {
            // Where the blade's plane crosses it, front to back.
            let corners = piece.pts.map { turned(CGPoint(x: $0.x + piece.off.x, y: $0.y + piece.off.y)) }
            var zs: [CGFloat] = []
            for k in corners.indices {
                let a = corners[k], b = corners[(k + 1) % corners.count]
                if (a.x - x) * (b.x - x) < 0 { zs.append(a.y + (b.y - a.y) * (x - a.x) / (b.x - a.x)) }
            }
            guard let z0 = zs.min(), let z1 = zs.max() else { continue }
            any = true
            near = max(near, z1)
            far = min(far, z0)
            let k = x - (n.x * piece.off.x + n.y * piece.off.y)
            if let (a, b) = piece.cut(n: n, c: k), min(a.area, b.area) >= Self.sliver * FirewoodPiece.wholeArea {
                cuts.append((i, a, b))
            }
        }
        if any {
            // The edge bites in the middle of what it crosses.
            let z = (near.isFinite && far.isFinite) ? (near + far) / 2 : 0
            return Aim(x: x, strike: SCNVector3(Float(x), top, Float(z)), cuts: cuts, glances: cuts.isEmpty)
        }
        // Nothing there: the axe goes into the block.
        var q = onLevel(p, y: 0) ?? SCNVector3(Float(x), 0, 0)
        let r = hypot(q.x, q.z), lim = Self.blockRadius * 0.85
        if r > lim { q = SCNVector3(q.x / r * lim, 0, q.z / r * lim) }
        return Aim(x: CGFloat(q.x), strike: q, cuts: [], glances: false)
    }

    @objc private func tapped(_ g: UITapGestureRecognizer) {
        swing(at: g.location(in: self))
    }

    override func accessibilityActivate() -> Bool {
        swing(at: CGPoint(x: blockMid.x + radius * 0.1, y: blockMid.y - radius))
        return true
    }

    /// The axe, hands on the haft, its edge on `strike`, raised by `angle`.
    private func pose(_ strike: SCNVector3) {
        axe.position = SCNVector3(strike.x, strike.y + 0.6, strike.z + Self.haft - 0.12)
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
        let duration = still ? 0.08 : 0.15
        axe.removeAllActions()
        pose(target.strike)
        axe.eulerAngles.x = Self.raised
        axe.isHidden = false
        axe.opacity = 0
        let fall = SCNAction.rotateTo(x: 0, y: 0, z: 0, duration: duration, usesShortestUnitArc: false)
        // Coming down from over your head, onto the wood ever faster.
        fall.timingFunction = { t in t * t }
        axe.runAction(.group([fall, .fadeIn(duration: duration * 0.5)]))
        run(for: 2)
        if !still { sound?.swish() }
        Task { @MainActor [weak self] in
            try? await Task.sleep(for: .milliseconds(Int(duration * 1000)))
            self?.blow(target)
        }
    }

    private func blow(_ aim: Aim) {
        if aim.cuts.isEmpty {
            if aim.glances {
                // Too near the edge to bite: the blade skims off.
                sound?.glance()
                knock.impactOccurred(intensity: 0.7)
                chips(at: aim.strike, count: 3)
            } else {
                // Into the bare block.
                sound?.knock()
                knock.impactOccurred(intensity: 0.8)
                chips(at: aim.strike, count: 4, tint: UIColor(red: 0.45, green: 0.40, blue: 0.34, alpha: 1))
            }
            lift(after: 0.14)
            return
        }
        sound?.split()
        snap.impactOccurred(intensity: 1)
        thud.impactOccurred(intensity: 1)
        chips(at: aim.strike, count: 9)

        let n = CGPoint(x: cos(state.turn), y: -sin(state.turn))
        var pieces: [FirewoodPiece] = [], offs: [CGPoint] = [], nodes: [SCNNode] = []
        var going: [(FirewoodPiece, CGPoint, SCNNode)] = []
        var cutAt: [Int: (FirewoodPiece, FirewoodPiece)] = [:]
        for (i, a, b) in aim.cuts { cutAt[i] = (a, b) }
        for i in state.pieces.indices {
            guard let (a, b) = cutAt[i] else {
                pieces.append(state.pieces[i]); offs.append(shown[i]); nodes.append(pieceNodes[i])
                continue
            }
            pieceNodes[i].removeFromParentNode()
            for (half, sign) in [(a, CGFloat(-1)), (b, CGFloat(1))] {
                var p = half
                p.off = CGPoint(x: p.off.x + n.x * Self.gap * sign, y: p.off.y + n.y * Self.gap * sign)
                let node = pieceNode(p, shown: shown[i])
                wood.addChildNode(node)
                if p.falls {
                    going.append((p, CGPoint(x: n.x * sign, y: n.y * sign), node))
                } else {
                    pieces.append(p); offs.append(shown[i]); nodes.append(node)
                }
            }
        }
        state.pieces = pieces
        shown = offs
        pieceNodes = nodes
        state.split += 1
        for (p, away, node) in going { tumble(node, piece: p, away: away) }
        teach()
        save()
        onSplit?()
        onCount?(state.split)
        run(for: 4)

        // The blade carries on into the cut.
        let follow = SCNAction.rotateTo(x: -0.1, y: 0, z: 0, duration: UIAccessibility.isReduceMotionEnabled ? 0 : 0.06, usesShortestUnitArc: false)
        follow.timingMode = .easeOut
        axe.runAction(follow)
        settingUp = state.pieces.isEmpty
        lift(after: 0.2)
        if state.pieces.isEmpty {
            Task { @MainActor [weak self] in
                try? await Task.sleep(for: .milliseconds(UIAccessibility.isReduceMotionEnabled ? 250 : 700))
                self?.setUp()
            }
        }
    }

    /// Back up and out of sight after the blow.
    private func lift(after delay: TimeInterval) {
        let up = SCNAction.rotateTo(x: 0.3, y: 0, z: 0, duration: 0.2, usesShortestUnitArc: false)
        up.timingMode = .easeOut
        let fade = SCNAction.fadeOut(duration: 0.18)
        axe.runAction(.sequence([.wait(duration: delay), .group([up, fade]), .hide()]))
        Task { @MainActor [weak self] in
            try? await Task.sleep(for: .milliseconds(Int((delay + 0.14) * 1000)))
            guard let self else { return }
            self.swinging = false
            if !self.settingUp, let q = self.queued { self.queued = nil; self.swing(at: q) }
        }
    }

    /// The next round is put on the block: it drops on and settles.
    private func setUp() {
        var next = Int.random(in: 0..<(FirewoodArt.woods.count - 1))
        if next >= state.wood { next += 1 }
        state.wood = next
        state.pieces = [.round()]
        shown = [.zero]
        save()
        rebuildWood()
        run(for: 1)
        if UIAccessibility.isReduceMotionEnabled {
            wood.opacity = 0
            wood.runAction(.fadeIn(duration: 0.2))
            settingUp = false
            return
        }
        wood.position.y = 2.6
        let drop = SCNAction.moveBy(x: 0, y: -2.6, z: 0, duration: 0.2)
        drop.timingFunction = { t in t * t }
        let bounce = SCNAction.sequence([.moveBy(x: 0, y: 0.07, z: 0, duration: 0.06), .moveBy(x: 0, y: -0.07, z: 0, duration: 0.07)])
        bounce.timingMode = .easeInEaseOut
        wood.runAction(.sequence([drop, bounce]))
        Task { @MainActor [weak self] in
            try? await Task.sleep(for: .milliseconds(200))
            guard let self else { return }
            self.sound?.knock()
            self.knock.impactOccurred(intensity: 0.6)
            self.settingUp = false
            if !self.swinging, let q = self.queued { self.queued = nil; self.swing(at: q) }
        }
    }

    /// A piece of firewood off the block: it topples away from the cut and
    /// tumbles into the yard, where it stays with the rest.
    private func tumble(_ node: SCNNode, piece: FirewoodPiece, away: CGPoint) {
        let world = node.worldTransform
        node.removeFromParentNode()
        node.transform = world
        scene.rootNode.addChildNode(node)
        if UIAccessibility.isReduceMotionEnabled {
            node.runAction(.sequence([.fadeOut(duration: 0.25), .removeFromParentNode()]))
            return
        }
        // Off the side of the block it was cut away to, and a little back,
        // so the yard fills round the block, not in front of it.
        let d = turned(away)
        let side: Float = abs(d.x) > 0.25 ? (d.x < 0 ? -1 : 1) : (Bool.random() ? 1 : -1)
        let body = SCNPhysicsBody(type: .dynamic, shape: SCNPhysicsShape(geometry: node.geometry!, options: [.type: SCNPhysicsShape.ShapeType.convexHull]))
        body.mass = 1
        body.friction = 0.8
        body.restitution = 0.18
        body.rollingFriction = 0.05
        body.damping = 0.05
        body.angularDamping = 0.25
        body.categoryBitMask = 1
        body.collisionBitMask = -1
        body.contactTestBitMask = -1
        node.physicsBody = body
        node.name = "firewood"
        body.velocity = SCNVector3(side * .random(in: 2.2...3.2), .random(in: 3.4...4.4), -.random(in: 0.2...1.4))
        // Tipping outward, top first.
        body.angularVelocity = SCNVector4(.random(in: -0.3...0.3), .random(in: -0.4...0.4), -side, .random(in: 4...6))
        thrown.append(node)
        while thrown.count > Self.keep {
            let old = thrown.removeFirst()
            old.runAction(.sequence([.fadeOut(duration: 0.4), .removeFromParentNode()]))
        }
        scnView.isPlaying = true
    }

    nonisolated func physicsWorld(_ world: SCNPhysicsWorld, didBegin contact: SCNPhysicsContact) {
        guard contact.collisionImpulse > 1.6,
              contact.nodeA.name == "firewood" || contact.nodeB.name == "firewood" else { return }
        Task { @MainActor [weak self] in self?.clatter() }
    }

    private func clatter() {
        let now = CACurrentMediaTime()
        guard now - lastClatter > 0.07 else { return }
        lastClatter = now
        sound?.clatter()
    }

    /// Splinters off the blow.
    private func chips(at w: SCNVector3, count: Int, tint: UIColor? = nil) {
        guard !UIAccessibility.isReduceMotionEnabled else { return }
        let pp = scnView.projectPoint(w)
        let p = CGPoint(x: CGFloat(pp.x), y: CGFloat(pp.y))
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
            overlay.addSublayer(l)
            let dir: CGFloat = Bool.random() ? 1 : -1
            sprites.append(Sprite(layer: l, v: CGVector(dx: dir * .random(in: 60...220), dy: -.random(in: 160...420)),
                                  spin: .random(in: -14...14), angle: .random(in: 0...6),
                                  floor: block.frame.maxY + .random(in: -10...22), landed: nil))
        }
        run()
    }

    private func teach() {
        guard state.taught != true, hasTurned, state.split > 0 else { return }
        state.taught = true
        UIView.animate(withDuration: 0.3) { self.hintBox.alpha = 0 } completion: { _ in self.hintBox.isHidden = true }
    }

    // MARK: Frames

    /// Keeps frames coming, and the scene playing, for a while at least.
    private func run(for seconds: CFTimeInterval = 0) {
        busyUntil = max(busyUntil, CACurrentMediaTime() + seconds)
        scnView.isPlaying = true
        guard link == nil else { return }
        last = CACurrentMediaTime()
        let l = CADisplayLink(target: self, selector: #selector(step))
        l.add(to: .main, forMode: .common)
        link = l
    }

    @objc private func step() {
        let now = CACurrentMediaTime(), dt = CGFloat(min(now - last, 1.0 / 30))
        last = now
        var busy = now < busyUntil
        if spin != 0 {
            turn(by: spin * dt)
            spin *= exp(-4.5 * dt)
            if abs(spin) < 0.08 { spin = 0; save() }
            busy = true
        }
        // The halves of a split part a little.
        for i in shown.indices where i < state.pieces.count && i < pieceNodes.count {
            let to = state.pieces[i].off
            let d = CGPoint(x: to.x - shown[i].x, y: to.y - shown[i].y)
            guard d != .zero else { continue }
            if abs(d.x) + abs(d.y) > 0.0005 {
                let f = min(1, dt * 22)
                shown[i] = CGPoint(x: shown[i].x + d.x * f, y: shown[i].y + d.y * f)
            } else {
                shown[i] = to
            }
            place(pieceNodes[i], state.pieces[i], shown[i])
            busy = true
        }
        if thrown.contains(where: { $0.physicsBody?.isResting == false }) { busy = true }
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
            scnView.isPlaying = false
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
            scnView.isPlaying = false
            spin = 0
            shown = state.pieces.map(\.off)
            for (i, node) in pieceNodes.enumerated() where i < state.pieces.count { place(node, state.pieces[i], shown[i]) }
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
                let r = self.radius * CGFloat(Self.blockRadius)
                let l = CAShapeLayer()
                l.path = UIBezierPath(ovalIn: CGRect(x: self.blockMid.x - r, y: self.blockMid.y - r * Self.tilt,
                                                     width: r * 2, height: r * 2 * Self.tilt)).cgPath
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
                // Three cuts side by side, then a quarter turn to cross them.
                for k in 0..<3 {
                    let p = CGPoint(x: self.blockMid.x + self.radius * (CGFloat(k) - 1 + (g.next() - 0.5) * 0.3) * 0.55,
                                    y: self.blockMid.y - self.radius * 1.3)
                    self.swing(at: p)
                    try? await Task.sleep(for: .seconds(0.7))
                    if !dev.contains("loop") { return }
                }
                for _ in 0..<24 {
                    self.turn(by: 0.065)
                    try? await Task.sleep(for: .milliseconds(16))
                }
            } while dev.contains("loop")
        }
    }
    #endif
}
