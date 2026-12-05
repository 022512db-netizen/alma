import SwiftUI
import UIKit

/// 小猫种鱼 — after the old children's story where a kitten watches the
/// farmers plant corn and buries a fish to grow more fish. In the story
/// nothing comes up; here it does. Tap the soil and the kitten's fish goes
/// in tail up, tap it to water it (it also grows on its own while the
/// agent works), and once it's a little tree hung with fish, tap to pick
/// them into the kitten's basket. The garden is kept between visits.
/// Everything is drawn here (Android: agents/FishGarden.kt, kept alike).
struct FishGardenYard: View {
    @State private var model = FishGardenModel()
    @AppStorage(FishGardenModel.totalKey) private var total = 0
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        GeometryReader { geo in
            let lay = FishLayout(size: geo.size)
            ZStack(alignment: .topLeading) {
                TimelineView(.animation) { tl in
                    Canvas { ctx, _ in
                        FishPainter(lay: lay, model: model, total: total,
                                    ink: FishInk(dark: scheme == .dark),
                                    now: tl.date.timeIntervalSince1970).paint(&ctx)
                    }
                }
                .accessibilityHidden(true)

                ForEach(0..<FishGardenModel.plotCount, id: \.self) { i in
                    let r = lay.hitRect(i)
                    Button { tap(i, lay) } label: { Color.clear.contentShape(Rectangle()) }
                        .buttonStyle(BareButton())
                        .frame(width: r.width, height: r.height)
                        .position(x: r.midX, y: r.midY)
                        .accessibilityLabel(Text(model.plots[i].stageName))
                        .accessibilityValue(Text(verbatim: "\(model.plots[i].stage)"))
                        .accessibilityIdentifier("fishPlot\(i)")
                }

                let k = lay.kittenRect
                Button {
                    Haptics.impact(.soft)
                    model.pet(now: Date().timeIntervalSince1970)
                } label: { Color.clear.contentShape(Rectangle()) }
                    .buttonStyle(BareButton())
                    .frame(width: k.width, height: k.height)
                    .position(x: k.midX, y: k.midY)
                    .accessibilityLabel(Text("Kitten"))
                    .accessibilityIdentifier("fishKitten")

                if model.plots.allSatisfy({ $0.stage == 0 }) {
                    Text("Tap the soil to plant a fish")
                        .font(.footnote)
                        .foregroundStyle(Theme.Text.tertiary)
                        .frame(width: geo.size.width)
                        .position(x: geo.size.width / 2, y: lay.horizon * 0.5)
                        .allowsHitTesting(false)
                        .transition(.opacity)
                        .accessibilityIdentifier("fishHint")
                }
            }
            .animation(.easeOut(duration: 0.2), value: model.plots.allSatisfy { $0.stage == 0 })
        }
        .task {
            // Fish grow on their own while the sheet is open, one stage a
            // while, and catch up on what they grew while it was shut.
            while !Task.isCancelled {
                model.tick(now: Date().timeIntervalSince1970)
                try? await Task.sleep(for: .seconds(1))
            }
        }
    }

    private func tap(_ i: Int, _ lay: FishLayout) {
        let now = Date().timeIntervalSince1970
        switch model.tap(i, now: now) {
        case .planted: Haptics.impact(.light)
        case .watered: Haptics.impact(.soft)
        case .picked(let n):
            total += n
            Haptics.impact(.medium)
            // One soft tick as each fish lands in the basket.
            for k in 0..<n {
                DispatchQueue.main.asyncAfter(deadline: .now() + FishGardenModel.flight + Double(k) * FishGardenModel.stagger) {
                    Haptics.impact(.light)
                }
            }
        case .busy: break
        }
    }
}

private struct BareButton: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View { configuration.label }
}

// MARK: - Model

@MainActor @Observable
final class FishGardenModel {
    static let plotCount = 6
    static let key = "agentGames.fish.garden"
    static let totalKey = "agentGames.fish.total"
    /// A stage a while: the fish grows on its own about every forty seconds.
    static let grow: TimeInterval = 40
    static let flight: TimeInterval = 0.55
    static let stagger: TimeInterval = 0.08
    /// Each tree bears this many fish.
    static let crop = 3

    struct Plot: Codable, Equatable {
        /// 0 bare soil, 1 a fish planted tail up, 2 a sprout, 3 a young tree, 4 hung with fish.
        var stage = 0
        /// When it reached that stage (seconds since 1970); it grows on from here.
        var since: Double = 0

        var stageName: LocalizedStringResource {
            switch stage {
            case 0: "Bare soil"
            case 1: "A fish, planted"
            case 2: "A sprout"
            case 3: "A young fish tree"
            default: "Fish to pick"
            }
        }
    }

    /// A stage change being drawn: the growth runs from `from` to `to`.
    struct Change { var from: Double; var to: Double; var at: Double; var dur: Double }

    var plots: [Plot]
    private(set) var changes: [Int: Change] = [:]
    /// When a plot was watered, for its drops.
    private(set) var drops: [Int: Double] = [:]
    /// When a plot was picked, for the tree going and the fish flying.
    private(set) var picks: [Int: Double] = [:]
    /// The plot the kitten looks at, and since when.
    private(set) var look: (plot: Int, at: Double)?
    private(set) var happyAt: Double = -10

    enum Tapped { case planted, watered, picked(Int), busy }

    init() {
        var plots = Array(repeating: Plot(), count: Self.plotCount)
        if let data = UserDefaults.standard.data(forKey: Self.key),
           let saved = try? JSONDecoder().decode([Plot].self, from: data), saved.count == Self.plotCount {
            plots = saved
        }
        #if DEBUG
        // ALMA_DEV_FISH=ripe|mix|empty: a garden to photograph.
        let now = Date().timeIntervalSince1970
        switch ProcessInfo.processInfo.environment["ALMA_DEV_FISH"] {
        case "ripe": plots = (0..<Self.plotCount).map { _ in Plot(stage: 4, since: now) }
        case "mix": plots = [0, 1, 2, 3, 4, 4].map { Plot(stage: $0, since: now) }
        case "empty": plots = Array(repeating: Plot(), count: Self.plotCount)
        default: break
        }
        #endif
        self.plots = plots
        catchUp(now: Date().timeIntervalSince1970, animate: false)
    }

    func growth(_ i: Int, now: Double) -> Double {
        let s = Double(plots[i].stage)
        guard let c = changes[i] else { return s }
        if now < c.at { return c.from }
        let p = (now - c.at) / c.dur
        if p >= 1 { return s }
        return c.from + (c.to - c.from) * FishEase.out(p)
    }

    func tap(_ i: Int, now: Double) -> Tapped {
        if let c = changes[i], now < c.at + c.dur * 0.6 { return .busy }
        if let p = picks[i], now < p + 0.35 { return .busy }
        look = (i, now)
        let g = growth(i, now: now)
        switch plots[i].stage {
        case 0:
            plots[i] = Plot(stage: 1, since: now)
            changes[i] = Change(from: 0, to: 1, at: now, dur: 0.45)
            save()
            return .planted
        case 1...3:
            plots[i] = Plot(stage: plots[i].stage + 1, since: now)
            drops[i] = now
            // The plant grows once the drops reach it.
            changes[i] = Change(from: g, to: Double(plots[i].stage), at: now + 0.22, dur: 0.5)
            save()
            return .watered
        default:
            plots[i] = Plot(stage: 0, since: now)
            changes[i] = nil
            picks[i] = now
            happyAt = now + Self.flight
            save()
            return .picked(Self.crop)
        }
    }

    func pet(now: Double) { happyAt = now }

    func tick(now: Double) { catchUp(now: now, animate: true) }

    private func catchUp(now: Double, animate: Bool) {
        var changed = false
        for i in plots.indices where (1...3).contains(plots[i].stage) {
            let from = Double(plots[i].stage)
            while (1...3).contains(plots[i].stage) && now - plots[i].since >= Self.grow {
                plots[i].stage += 1
                plots[i].since += Self.grow
                changed = true
            }
            if animate && Double(plots[i].stage) != from {
                changes[i] = Change(from: from, to: Double(plots[i].stage), at: now, dur: 0.6)
            }
        }
        if changed { save() }
    }

    private func save() {
        if let data = try? JSONEncoder().encode(plots) { UserDefaults.standard.set(data, forKey: Self.key) }
    }

    /// The fish flying to the basket right now, for the count shown in it.
    func inFlight(now: Double) -> Int {
        picks.values.reduce(0) { n, at in
            n + (0..<Self.crop).filter { k in now < at + Self.flight + Double(k) * Self.stagger }.count
        }
    }

    func happy(now: Double) -> Double {
        let d = now - happyAt
        return d >= 0 && d < 1.1 ? d / 1.1 : -1
    }

    func looking(now: Double) -> Int? {
        guard let l = look, now - l.at < 3 else { return nil }
        return l.plot
    }
}

enum FishEase {
    /// Close to cubic-bezier(.23, 1, .32, 1): quick, then settling.
    static func out(_ p: Double) -> Double { 1 - pow(1 - min(max(p, 0), 1), 4) }
    static func clamp(_ v: Double) -> Double { min(max(v, 0), 1) }
}

// MARK: - Layout

/// Where things are in the yard: two beds of three plots, the kitten at
/// the front left and its basket at the front right.
struct FishLayout {
    let w: CGFloat
    let h: CGFloat
    init(size: CGSize) { w = size.width; h = size.height }

    /// The scene's unit: about a tree's height.
    var u: CGFloat { min(w * 0.27, h * 0.21) }
    var horizon: CGFloat { h * 0.24 }

    func plot(_ i: Int) -> (at: CGPoint, scale: CGFloat) {
        let back = i < 3
        let xs: [CGFloat] = back ? [0.25, 0.5, 0.75] : [0.19, 0.5, 0.81]
        return (CGPoint(x: w * xs[i % 3], y: h * (back ? 0.45 : 0.66)), back ? 0.84 : 1)
    }

    func hitRect(_ i: Int) -> CGRect {
        let (p, s) = plot(i)
        let k = u * s
        return CGRect(x: p.x - 0.48 * k, y: p.y - 1.0 * k, width: 0.96 * k, height: 1.2 * k)
    }

    var kittenBase: CGPoint { CGPoint(x: w * 0.15, y: h * 0.975) }
    var kittenH: CGFloat { u * 1.05 }
    var kittenRect: CGRect {
        CGRect(x: kittenBase.x - kittenH * 0.4, y: kittenBase.y - kittenH, width: kittenH * 0.95, height: kittenH)
    }
    var basketBase: CGPoint { CGPoint(x: w * 0.84, y: h * 0.965) }
    var basketH: CGFloat { u * 0.42 }

    /// Where the fish hang on a ripe tree, in the yard, nose up.
    func crop(_ i: Int) -> [CGPoint] {
        let (p, s) = plot(i)
        let k = u * s
        return FishShapes.cropPoints(top: FishShapes.stemTop(g: 4)).map {
            CGPoint(x: p.x + $0.x * k, y: p.y + ($0.y + FishShapes.hangL / 2) * k)
        }
    }

    /// Where a picked fish lands in the basket.
    func landing(_ k: Int) -> CGPoint {
        let xs: [CGFloat] = [-0.2, 0.22, 0.02]
        return CGPoint(x: basketBase.x + xs[k % 3] * basketH, y: basketBase.y - basketH * 0.95)
    }
}

// MARK: - Drawing

struct FishInk {
    let dark: Bool
    var sky: Color { Theme.Text.primary.opacity(0.035) }
    var ground: Color { dark ? Color(hex: 0x40372E) : Color(hex: 0xE2D4BF) }
    var bed: Color { dark ? Color(hex: 0x4A3F34) : Color(hex: 0xD6C4AA) }
    var mound: Color { dark ? Color(hex: 0x564839) : Color(hex: 0xC9B394) }
    var hole: Color { dark ? Color(hex: 0x2F2721) : Color(hex: 0x9C8366) }
    var stem: Color { dark ? Color(hex: 0x6F8B60) : Color(hex: 0x7C9A69) }
    var leaf: Color { dark ? Color(hex: 0x7C9A6C) : Color(hex: 0x95B282) }
    var fish: Color { dark ? Color(hex: 0x8199AD) : Color(hex: 0x8FAABF) }
    var fin: Color { dark ? Color(hex: 0x667F95) : Color(hex: 0x7090A8) }
    var eye: Color { Color(hex: 0x2E2A28) }
    var drop: Color { dark ? Color(hex: 0x7EA6C2) : Color(hex: 0x8DB8D6) }
    var fur: Color { dark ? Color(hex: 0xC48E5C) : Color(hex: 0xE0A86E) }
    var stripe: Color { dark ? Color(hex: 0x9E6E44) : Color(hex: 0xC48850) }
    var cream: Color { dark ? Color(hex: 0xDCCBB2) : Color(hex: 0xF6E9D6) }
    var pink: Color { Color(hex: 0xE3A39A) }
    var basket: Color { dark ? Color(hex: 0x8A7152) : Color(hex: 0xCBAA7B) }
    var weave: Color { dark ? Color(hex: 0x6C5940) : Color(hex: 0xAC8A5C) }
    var hairline: Color { Theme.Text.primary.opacity(dark ? 0.1 : 0.07) }
}

private extension Color {
    init(hex: UInt32) {
        self.init(red: Double((hex >> 16) & 0xFF) / 255, green: Double((hex >> 8) & 0xFF) / 255, blue: Double(hex & 0xFF) / 255)
    }
}

/// The shapes, in a plot's own units (1 = the scene's unit, y up negative,
/// the mound's middle at 0,0). Android draws the same numbers.
enum FishShapes {
    static let buriedL: CGFloat = 0.4
    static let hangL: CGFloat = 0.26

    static func stemH(g: Double) -> CGFloat {
        if g <= 1 { return 0 }
        if g <= 2 { return 0.28 * (g - 1) }
        if g <= 3 { return 0.28 + 0.32 * (g - 2) }
        return 0.6 + 0.12 * min(g - 3, 1)
    }

    static func stemTop(g: Double, sway: CGFloat = 0) -> CGPoint {
        let h = stemH(g: g)
        return CGPoint(x: sway * h, y: -h - 0.04)
    }

    /// Twig ends the fish hang from, around the top of the stem.
    static func cropPoints(top t: CGPoint) -> [CGPoint] {
        [CGPoint(x: t.x - 0.24, y: t.y + 0.02), CGPoint(x: t.x + 0.24, y: t.y + 0.02), CGPoint(x: t.x + 0.02, y: t.y - 0.14)]
    }

    /// A fish of length `l`, its middle at 0,0, nose to +x.
    static func body(_ l: CGFloat) -> Path {
        var p = Path()
        p.move(to: CGPoint(x: 0.5 * l, y: 0))
        p.addCurve(to: CGPoint(x: -0.3 * l, y: 0), control1: CGPoint(x: 0.38 * l, y: -0.3 * l), control2: CGPoint(x: -0.12 * l, y: -0.22 * l))
        p.addCurve(to: CGPoint(x: 0.5 * l, y: 0), control1: CGPoint(x: -0.12 * l, y: 0.22 * l), control2: CGPoint(x: 0.38 * l, y: 0.3 * l))
        p.closeSubpath()
        return p
    }

    static func tail(_ l: CGFloat) -> Path {
        var p = Path()
        p.move(to: CGPoint(x: -0.24 * l, y: 0))
        p.addLine(to: CGPoint(x: -0.52 * l, y: -0.21 * l))
        p.addQuadCurve(to: CGPoint(x: -0.44 * l, y: 0), control: CGPoint(x: -0.45 * l, y: -0.08 * l))
        p.addQuadCurve(to: CGPoint(x: -0.52 * l, y: 0.21 * l), control: CGPoint(x: -0.45 * l, y: 0.08 * l))
        p.closeSubpath()
        return p
    }

    static func gill(_ l: CGFloat) -> Path {
        var p = Path()
        p.move(to: CGPoint(x: 0.17 * l, y: -0.13 * l))
        p.addQuadCurve(to: CGPoint(x: 0.17 * l, y: 0.13 * l), control: CGPoint(x: 0.25 * l, y: 0))
        return p
    }

    /// An almond leaf from 0,0 to `len` along +x.
    static func leaf(_ len: CGFloat) -> Path {
        var p = Path()
        p.move(to: .zero)
        p.addCurve(to: CGPoint(x: len, y: 0), control1: CGPoint(x: len * 0.3, y: -len * 0.34), control2: CGPoint(x: len * 0.75, y: -len * 0.22))
        p.addCurve(to: .zero, control1: CGPoint(x: len * 0.75, y: len * 0.22), control2: CGPoint(x: len * 0.3, y: len * 0.34))
        p.closeSubpath()
        return p
    }
}

struct FishPainter {
    let lay: FishLayout
    let model: FishGardenModel
    let total: Int
    let ink: FishInk
    let now: Double

    @MainActor func paint(_ ctx: inout GraphicsContext) {
        let w = lay.w, h = lay.h, u = lay.u
        ctx.fill(Path(CGRect(x: 0, y: 0, width: w, height: h)), with: .color(ink.sky))

        // The ground, its edge a soft rise, and the two beds.
        var ground = Path()
        ground.move(to: CGPoint(x: 0, y: lay.horizon + u * 0.06))
        ground.addQuadCurve(to: CGPoint(x: w, y: lay.horizon + u * 0.02), control: CGPoint(x: w * 0.55, y: lay.horizon - u * 0.1))
        ground.addLine(to: CGPoint(x: w, y: h))
        ground.addLine(to: CGPoint(x: 0, y: h))
        ground.closeSubpath()
        ctx.fill(ground, with: .color(ink.ground))
        for row in 0..<2 {
            let (p, s) = lay.plot(row * 3)
            let bh = u * s * 0.3
            let r = CGRect(x: w * 0.05, y: p.y - bh * 0.5, width: w * 0.9, height: bh)
            ctx.fill(Path(roundedRect: r, cornerRadius: bh / 2), with: .color(ink.bed))
        }

        for i in 0..<FishGardenModel.plotCount { paintPlot(&ctx, i) }
        paintKitten(&ctx)
        paintBasket(&ctx)
        paintFlights(&ctx)
    }

    @MainActor private func paintPlot(_ ctx: inout GraphicsContext, _ i: Int) {
        let (p, s) = lay.plot(i)
        var c = ctx
        c.translateBy(x: p.x, y: p.y)
        c.scaleBy(x: lay.u * s, y: lay.u * s)
        let hair = 1 / (lay.u * s)
        let g = model.growth(i, now: now)
        let phase = Double(i) * 1.7
        let sway = CGFloat(sin(now * 1.1 + phase)) * 0.06

        // The tree just picked sinks away while the fish fly.
        if let at = model.picks[i], now - at < 0.32 {
            let q = FishEase.clamp((now - at) / 0.32)
            var o = c
            o.opacity = 1 - q
            o.translateBy(x: 0, y: 0.12 * q)
            o.scaleBy(x: 1, y: 1 - 0.5 * q)
            paintPlant(&o, g: 3.999, sway: sway, phase: phase, hair: hair, fish: false)
        }

        c.fill(Path(ellipseIn: CGRect(x: -0.4, y: -0.085, width: 0.8, height: 0.17)), with: .color(ink.mound))
        if g < 1.6 {
            var hc = c
            hc.opacity = g < 1 ? 1 : 1 - (g - 1) / 0.6
            hc.fill(Path(ellipseIn: CGRect(x: -0.11, y: -0.045, width: 0.22, height: 0.06)), with: .color(ink.hole))
        }

        // The fish planted tail up, until the sprout takes its place.
        if g > 0 && g < 2 {
            let e = FishEase.out(min(g, 1))
            var f = c
            f.opacity = g <= 1 ? min(1, g * 3) : max(0, 1 - (g - 1) * 1.6)
            f.clip(to: Path(CGRect(x: -1, y: -3, width: 2, height: 3 - 0.015)))
            f.translateBy(x: 0, y: 0.07 - (1 - e) * 0.75)
            f.rotate(by: .degrees(90 + sin(now * 2 + phase) * 3))
            paintFish(&f, l: FishShapes.buriedL, hair: hair)
        }

        if g > 1 { paintPlant(&c, g: g, sway: sway, phase: phase, hair: hair, fish: true) }

        // Water: a few drops falling onto the mound.
        if let at = model.drops[i], now - at < 0.6 {
            for k in 0..<5 {
                let t = (now - at - Double(k) * 0.05) / 0.3
                guard t > 0 && t < 1 else { continue }
                let x = CGFloat(k - 2) * 0.09 + CGFloat((k * 37) % 7) * 0.008
                let y = -0.95 + CGFloat(t * t) * 0.9
                var d = c
                d.opacity = t < 0.85 ? 1 : (1 - t) / 0.15
                d.fill(drop(at: CGPoint(x: x, y: y), r: 0.028), with: .color(ink.drop))
            }
        }
    }

    private func drop(at p: CGPoint, r: CGFloat) -> Path {
        var d = Path()
        d.move(to: CGPoint(x: p.x, y: p.y - r * 2.2))
        d.addQuadCurve(to: CGPoint(x: p.x + r, y: p.y), control: CGPoint(x: p.x + r * 0.9, y: p.y - r))
        d.addArc(center: p, radius: r, startAngle: .zero, endAngle: .degrees(180), clockwise: false)
        d.addQuadCurve(to: CGPoint(x: p.x, y: p.y - r * 2.2), control: CGPoint(x: p.x - r * 0.9, y: p.y - r))
        return d
    }

    @MainActor private func paintPlant(_ c: inout GraphicsContext, g: Double, sway: CGFloat, phase: Double, hair: CGFloat, fish: Bool) {
        let h = FishShapes.stemH(g: g)
        let top = FishShapes.stemTop(g: g, sway: sway)
        var stem = Path()
        stem.move(to: CGPoint(x: 0, y: -0.03))
        stem.addQuadCurve(to: top, control: CGPoint(x: sway * h * 0.2, y: -0.04 - h * 0.55))
        c.stroke(stem, with: .color(ink.stem), style: StrokeStyle(lineWidth: 0.034, lineCap: .round))

        func leafAt(_ f: CGFloat, len: CGFloat, angle: Double) {
            guard len > 0.005 else { return }
            var l = c
            // A point on the stem's curve at fraction f.
            let q = f
            let cx = sway * h * 0.2, cy = -0.04 - h * 0.55
            let x = 2 * (1 - q) * q * cx + q * q * top.x
            let y = (1 - q) * (1 - q) * -0.03 + 2 * (1 - q) * q * cy + q * q * top.y
            l.translateBy(x: x, y: y)
            l.rotate(by: .radians(angle + Double(sway) * 1.5))
            l.fill(FishShapes.leaf(len), with: .color(ink.leaf))
        }
        // The first pair, the sprout's, then a second pair, then the crown.
        let a = CGFloat(FishEase.out(FishEase.clamp(g - 1)))
        let pair1At: CGFloat = g < 2 ? 1 : 0.28 / max(h, 0.28)
        leafAt(pair1At, len: 0.17 * a, angle: -.pi * 0.85)
        leafAt(pair1At, len: 0.17 * a, angle: -.pi * 0.15)
        if g > 2 {
            let b = CGFloat(FishEase.out(FishEase.clamp(g - 2)))
            let pair2At: CGFloat = g < 3 ? 0.97 : 0.6 / h
            leafAt(pair2At, len: 0.2 * b, angle: -.pi * 0.9)
            leafAt(pair2At, len: 0.2 * b, angle: -.pi * 0.1)
        }
        if g > 3 {
            let f = CGFloat(FishEase.out(FishEase.clamp(g - 3)))
            leafAt(1, len: 0.16 * f, angle: -.pi * 0.7)
            leafAt(1, len: 0.16 * f, angle: -.pi * 0.3)
            // Twigs and the fish hanging from them, nose up.
            for (k, end) in FishShapes.cropPoints(top: top).enumerated() {
                let tip = CGPoint(x: top.x + (end.x - top.x) * f, y: top.y + (end.y - top.y) * f)
                var twig = Path()
                twig.move(to: top)
                twig.addQuadCurve(to: tip, control: CGPoint(x: (top.x + tip.x) / 2, y: min(top.y, tip.y) - 0.05 * f))
                c.stroke(twig, with: .color(ink.stem), style: StrokeStyle(lineWidth: 0.022, lineCap: .round))
                guard fish else { continue }
                var fc = c
                fc.translateBy(x: tip.x, y: tip.y)
                fc.rotate(by: .radians(sin(now * 1.6 + phase + Double(k) * 1.3) * 0.14))
                fc.scaleBy(x: f, y: f)
                fc.translateBy(x: 0, y: FishShapes.hangL / 2)
                fc.rotate(by: .degrees(-90))
                paintFish(&fc, l: FishShapes.hangL, hair: hair)
            }
        }
    }

    private func paintFish(_ c: inout GraphicsContext, l: CGFloat, hair: CGFloat) {
        c.fill(FishShapes.tail(l), with: .color(ink.fin))
        c.fill(FishShapes.body(l), with: .color(ink.fish))
        c.stroke(FishShapes.gill(l), with: .color(ink.fin), style: StrokeStyle(lineWidth: max(hair, 0.03 * l), lineCap: .round))
        c.fill(Path(ellipseIn: CGRect(x: 0.3 * l - 0.035 * l, y: -0.06 * l - 0.035 * l, width: 0.07 * l, height: 0.07 * l)), with: .color(ink.eye))
    }

    // The kitten, sitting, in its own units: 1 = its height, 0 at the top.
    @MainActor private func paintKitten(_ ctx: inout GraphicsContext) {
        let kh = lay.kittenH
        let base = lay.kittenBase
        let happy = model.happy(now: now)
        var c = ctx
        let bounce = happy >= 0 ? CGFloat(sin(happy * .pi * 2) * (1 - happy)) * 0.05 : 0
        c.translateBy(x: base.x, y: base.y - kh * (1 + max(bounce, 0)))
        c.scaleBy(x: kh, y: kh)
        let hair = 1 / kh

        // Tail, swaying, livelier while happy.
        let wag = sin(now * (happy >= 0 ? 6 : 1.4)) * (happy >= 0 ? 0.09 : 0.05)
        var tail = Path()
        tail.move(to: CGPoint(x: 0.2, y: 0.9))
        tail.addCurve(to: CGPoint(x: 0.5 + wag * 0.6, y: 0.5 + abs(wag) * 0.3),
                      control1: CGPoint(x: 0.52, y: 0.96), control2: CGPoint(x: 0.6 + wag, y: 0.72))
        c.stroke(tail, with: .color(ink.fur), style: StrokeStyle(lineWidth: 0.085, lineCap: .round))

        c.fill(Path(ellipseIn: CGRect(x: -0.29, y: 0.37, width: 0.58, height: 0.62)), with: .color(ink.fur))
        c.fill(Path(ellipseIn: CGRect(x: -0.13, y: 0.5, width: 0.26, height: 0.4)), with: .color(ink.cream))
        for sx in [-1.0, 1.0] as [CGFloat] {
            c.fill(Path(ellipseIn: CGRect(x: sx * 0.11 - 0.085, y: 0.93, width: 0.17, height: 0.09)), with: .color(ink.cream))
        }

        // Ears, then the head over them.
        for sx in [-1.0, 1.0] as [CGFloat] {
            var ear = Path()
            ear.move(to: CGPoint(x: sx * 0.29, y: 0.24))
            ear.addLine(to: CGPoint(x: sx * 0.25, y: -0.02))
            ear.addLine(to: CGPoint(x: sx * 0.06, y: 0.1))
            ear.closeSubpath()
            c.fill(ear, with: .color(ink.fur))
            var inner = Path()
            inner.move(to: CGPoint(x: sx * 0.24, y: 0.18))
            inner.addLine(to: CGPoint(x: sx * 0.225, y: 0.05))
            inner.addLine(to: CGPoint(x: sx * 0.13, y: 0.11))
            inner.closeSubpath()
            c.fill(inner, with: .color(ink.pink))
        }
        c.fill(Path(ellipseIn: CGRect(x: -0.31, y: 0.04, width: 0.62, height: 0.52)), with: .color(ink.fur))
        for x in [-0.075, 0.0, 0.075] as [CGFloat] {
            var s = Path()
            s.move(to: CGPoint(x: x, y: 0.06))
            s.addLine(to: CGPoint(x: x * 0.8, y: 0.14))
            c.stroke(s, with: .color(ink.stripe), style: StrokeStyle(lineWidth: 0.024, lineCap: .round))
        }
        c.fill(Path(ellipseIn: CGRect(x: -0.13, y: 0.3, width: 0.26, height: 0.15)), with: .color(ink.cream))

        // Eyes: on the plot last tapped, blinking now and then; ^ ^ when happy.
        var ex: CGFloat = 0.012, ey: CGFloat = 0
        if let i = model.looking(now: now) {
            let p = lay.plot(i).at
            let dx = p.x - lay.kittenBase.x, dy = p.y - (lay.kittenBase.y - kh * 0.7)
            let d = max(hypot(dx, dy), 1)
            ex = dx / d * 0.025
            ey = dy / d * 0.018
        }
        let blink = happy < 0 && fmod(now, 4.3) < 0.13
        for sx in [-1.0, 1.0] as [CGFloat] {
            let cx = sx * 0.12 + ex, cy = 0.28 + ey
            if happy >= 0 {
                var arc = Path()
                arc.move(to: CGPoint(x: cx - 0.042, y: cy + 0.012))
                arc.addQuadCurve(to: CGPoint(x: cx + 0.042, y: cy + 0.012), control: CGPoint(x: cx, y: cy - 0.05))
                c.stroke(arc, with: .color(ink.eye), style: StrokeStyle(lineWidth: 0.02, lineCap: .round))
            } else {
                let ry: CGFloat = blink ? 0.006 : 0.046
                c.fill(Path(ellipseIn: CGRect(x: cx - 0.033, y: cy - ry, width: 0.066, height: ry * 2)), with: .color(ink.eye))
            }
        }
        var nose = Path()
        nose.move(to: CGPoint(x: -0.022, y: 0.345))
        nose.addLine(to: CGPoint(x: 0.022, y: 0.345))
        nose.addLine(to: CGPoint(x: 0, y: 0.37))
        nose.closeSubpath()
        c.fill(nose, with: .color(ink.pink))
        var mouth = Path()
        for sx in [-1.0, 1.0] as [CGFloat] {
            mouth.move(to: CGPoint(x: 0, y: 0.368))
            mouth.addQuadCurve(to: CGPoint(x: sx * 0.042, y: 0.388), control: CGPoint(x: sx * 0.008, y: 0.398))
        }
        c.stroke(mouth, with: .color(ink.eye.opacity(0.7)), style: StrokeStyle(lineWidth: max(hair, 0.01), lineCap: .round))
        var whiskers = Path()
        for sx in [-1.0, 1.0] as [CGFloat] {
            whiskers.move(to: CGPoint(x: sx * 0.14, y: 0.355)); whiskers.addLine(to: CGPoint(x: sx * 0.37, y: 0.33))
            whiskers.move(to: CGPoint(x: sx * 0.14, y: 0.375)); whiskers.addLine(to: CGPoint(x: sx * 0.37, y: 0.39))
        }
        c.stroke(whiskers, with: .color(ink.eye.opacity(0.45)), style: StrokeStyle(lineWidth: max(hair, 0.008), lineCap: .round))
    }

    // The basket: in its own units, 1 = its height, 0 at its foot.
    @MainActor private func paintBasket(_ ctx: inout GraphicsContext) {
        let bh = lay.basketH
        var c = ctx
        c.translateBy(x: lay.basketBase.x, y: lay.basketBase.y)
        c.scaleBy(x: bh, y: bh)
        let hair = 1 / bh
        c.fill(Path(ellipseIn: CGRect(x: -0.7, y: -0.92, width: 1.4, height: 0.24)), with: .color(ink.weave))
        let shown = min(max(total - model.inFlight(now: now), 0), 5)
        let slots: [(CGFloat, Double)] = [(-0.25, -100), (0.22, -72), (-0.02, -88), (0.42, -58), (-0.44, -120)]
        for k in 0..<shown {
            var f = c
            f.translateBy(x: slots[k].0, y: -0.86)
            f.rotate(by: .degrees(slots[k].1))
            f.translateBy(x: 0.18, y: 0)
            paintFish(&f, l: 0.62, hair: hair)
        }
        var front = Path()
        front.move(to: CGPoint(x: -0.7, y: -0.8))
        front.addQuadCurve(to: CGPoint(x: 0.7, y: -0.8), control: CGPoint(x: 0, y: -0.62))
        front.addLine(to: CGPoint(x: 0.54, y: -0.08))
        front.addQuadCurve(to: CGPoint(x: -0.54, y: -0.08), control: CGPoint(x: 0, y: 0.04))
        front.closeSubpath()
        c.fill(front, with: .color(ink.basket))
        var weave = Path()
        for y in [-0.56, -0.34] as [CGFloat] {
            let x = 0.7 - (y + 0.8) * 0.16 / 0.72 - 0.02
            weave.move(to: CGPoint(x: -x, y: y))
            weave.addQuadCurve(to: CGPoint(x: x, y: y), control: CGPoint(x: 0, y: y + 0.13))
        }
        for x in [-0.36, 0.0, 0.36] as [CGFloat] {
            weave.move(to: CGPoint(x: x, y: -0.7 + abs(x) * 0.0))
            weave.addLine(to: CGPoint(x: x * 0.82, y: -0.06))
        }
        c.stroke(weave, with: .color(ink.weave), style: StrokeStyle(lineWidth: max(hair, 0.03)))
        var rim = Path()
        rim.move(to: CGPoint(x: -0.7, y: -0.8))
        rim.addQuadCurve(to: CGPoint(x: 0.7, y: -0.8), control: CGPoint(x: 0, y: -0.62))
        c.stroke(rim, with: .color(ink.weave), style: StrokeStyle(lineWidth: 0.08, lineCap: .round))
    }

    /// Picked fish on their way to the basket: an arc, turning to lie down.
    @MainActor private func paintFlights(_ ctx: inout GraphicsContext) {
        for (i, at) in model.picks {
            let starts = lay.crop(i)
            let s = lay.plot(i).scale
            for k in 0..<FishGardenModel.crop {
                let t = (now - at - Double(k) * FishGardenModel.stagger) / FishGardenModel.flight
                guard t < 1 else { continue }
                let q = CGFloat(FishEase.clamp(t))
                let a = starts[k], b = lay.landing(k)
                let mid = CGPoint(x: (a.x + b.x) / 2, y: min(a.y, b.y) - lay.u * 0.9)
                let x = (1 - q) * (1 - q) * a.x + 2 * (1 - q) * q * mid.x + q * q * b.x
                let y = (1 - q) * (1 - q) * a.y + 2 * (1 - q) * q * mid.y + q * q * b.y
                var f = ctx
                f.translateBy(x: x, y: y)
                let l = lay.u * (FishShapes.hangL * s + (0.62 * lay.basketH / lay.u - FishShapes.hangL * s) * q)
                f.rotate(by: .degrees(-90 + Double(q) * 360 + Double(k) * 12))
                paintFish(&f, l: l, hair: 1)
            }
        }
    }
}
