import AVFoundation
import CoreMotion
import ImageIO
import SwiftUI
import UIKit

/// The games offered while an agent works.
enum AgentGame: String, CaseIterable {
    case bubbles, firewood

    static let storageKey = "agentGames.game"

    var title: LocalizedStringResource {
        switch self {
        case .bubbles: "Bubble Wrap"
        case .firewood: "Firewood"
        }
    }

    var symbol: String {
        switch self {
        case .bubbles: "circle.grid.2x2"
        case .firewood: "flame"
        }
    }

    var tip: LocalizedStringResource {
        switch self {
        case .bubbles: "Restless? Pop some bubbles"
        case .firewood: "Restless? Split some firewood"
        }
    }
}

/// A game to play while an agent works, opened from the working bar:
/// a sheet of bubble wrap to squeeze, or rounds to split on a block. Each
/// keeps its place between visits; the header switches between them.
/// The strip on top keeps the agent in view and says when it's done.
struct BubbleWrapSheet: View {
    let agentName: String
    let status: AgentStatus
    let working: Bool
    /// The agent waits on the reader: a permission to give or a question to
    /// answer, the chat's prompt card. It may still count as working (a
    /// question asked from inside a turn), and it outranks that: popping on
    /// while it waits for an Allow is the wait the game was meant to ease
    /// (X: @lanyang_ai).
    var needsYou = false
    let activity: String?
    let start: Date
    @Environment(\.dismiss) private var dismiss
    @AppStorage(AgentGame.storageKey) private var game: AgentGame = .bubbles
    @AppStorage("bubbleWrap.total") private var total = 0
    @State private var popped = 0
    @State private var count = 0
    @State private var split = 0
    @State private var fresh = 0
    @State private var rolled = false
    @State private var sound = PopSound()
    #if DEBUG
    /// ALMA_DEV_BUBBLES=…,ask: the agent stops to ask a moment after the sheet opens.
    @State private var devAsk = false
    #endif

    var body: some View {
        VStack(spacing: 0) {
            HStack(alignment: .center) {
                VStack(alignment: .leading, spacing: 2) {
                    switcher
                    Group {
                        switch game {
                        case .bubbles: Text(verbatim: "\(popped) / \(count)")
                        case .firewood: Text("\(split) split")
                        }
                    }
                    .font(.footnote.monospacedDigit())
                    .foregroundStyle(Theme.Text.secondary)
                    .contentTransition(.numericText())
                    .accessibilityIdentifier("agentGameScore")
                }
                Spacer()
                Button("Close", systemImage: "xmark") { dismiss() }
                    .labelStyle(.iconOnly)
                    .font(.body.weight(.semibold))
                    .foregroundStyle(Theme.Text.secondary)
                    .frame(width: 30, height: 30)
                    .background(Theme.Text.primary.opacity(0.07), in: Circle())
                    .buttonStyle(.pressable)
                    .accessibilityIdentifier("bubbleWrapClose")
            }
            .padding(.horizontal, 20)
            .padding(.top, 20)
            .padding(.bottom, 10)

            strip
                .padding(.horizontal, 16)
                .padding(.bottom, 12)

            switch game {
            case .bubbles:
                BubbleFilm(fresh: fresh, rolled: $rolled, sound: sound) { popped, count in
                    self.popped = popped
                    self.count = count
                } onPop: {
                    total += 1
                }
                .clipShape(RoundedRectangle(cornerRadius: 16, style: .continuous))
                .padding(.horizontal, 12)
                .accessibilityIdentifier("bubbleWrapFilm")

                HStack(spacing: 8) {
                    Group {
                        if rolled {
                            Text("Turn the phone to wring it")
                        } else {
                            Text("\(total) popped in all")
                        }
                    }
                    .font(.footnote.monospacedDigit())
                    .foregroundStyle(Theme.Text.tertiary)
                    .lineLimit(2)
                    .accessibilityIdentifier("bubbleWrapFooter")
                    Spacer(minLength: 4)
                    footerButton(rolled ? "Unroll" : "Roll Up", id: "bubbleWrapRoll") {
                        rolled.toggle()
                    }
                    footerButton("New Sheet", id: "bubbleWrapFresh") {
                        fresh += 1
                    }
                }
                .padding(.horizontal, 20)
                .padding(.vertical, 12)
            case .firewood:
                FirewoodYard(sound: sound) { split in
                    self.split = split
                } onSplit: {}
                .clipShape(RoundedRectangle(cornerRadius: 16, style: .continuous))
                .padding(.horizontal, 12)
                .padding(.bottom, 12)
                .accessibilityIdentifier("firewoodYard")
            }
        }
        .background(Theme.Surface.background.ignoresSafeArea())
        .presentationDragIndicator(.visible)
        .onAppear { sound.start() }
        #if DEBUG
        .task {
            guard ProcessInfo.processInfo.environment["ALMA_DEV_BUBBLES"]?.contains("ask") == true else { return }
            try? await Task.sleep(for: .seconds(2))
            devAsk = true
        }
        #endif
        .onDisappear { sound.stop() }
        .onChange(of: working) { was, now in
            if was && !now && !needsYou { Haptics.notify(status == .blocked ? .warning : .success) }
        }
        .onChange(of: needsYou) { was, now in
            if !was && now { Haptics.notify(.warning) }
        }
    }

    private func footerButton(_ title: LocalizedStringKey, id: String, action: @escaping () -> Void) -> some View {
        Button {
            Haptics.selection()
            action()
        } label: {
            Text(title)
                .font(.footnote.weight(.semibold))
                .foregroundStyle(Theme.Text.primary)
                .padding(.horizontal, 14)
                .padding(.vertical, 7)
                .background(Theme.Text.primary.opacity(0.07), in: Capsule())
                .fixedSize()
        }
        .buttonStyle(.pressable)
        .accessibilityIdentifier(id)
    }

    /// The title, which is also the way to the other game.
    private var switcher: some View {
        Menu {
            Picker(selection: $game) {
                ForEach(AgentGame.allCases, id: \.self) { g in
                    Label { Text(g.title) } icon: { Image(systemName: g.symbol) }.tag(g)
                }
            } label: {
                EmptyView()
            }
        } label: {
            HStack(spacing: 4) {
                Text(game.title)
                    .font(.headline)
                    .foregroundStyle(Theme.Text.primary)
                Image(systemName: "chevron.up.chevron.down")
                    .font(.caption2.weight(.semibold))
                    .foregroundStyle(Theme.Text.tertiary)
            }
            .contentShape(Rectangle())
        }
        .onChange(of: game) { Haptics.selection() }
        .accessibilityIdentifier("agentGameSwitcher")
    }

    /// What the agent is up to, the way the working bar says it; once it
    /// stops, a way back to the chat.
    @ViewBuilder private var strip: some View {
        HStack(spacing: 8) {
            if working && !waits {
                AlmaBusy(side: 20)
                Text(verbatim: "\(agentName) · \(activity ?? String(localized: "Working…"))")
                    .font(.footnote)
                    .foregroundStyle(Theme.Text.secondary)
                    .lineLimit(1)
                    .truncationMode(.middle)
                Spacer(minLength: 0)
                Text(timerInterval: start...Date.distantFuture, countsDown: false)
                    .font(.footnote.monospacedDigit())
                    .foregroundStyle(Theme.Text.tertiary)
                    .fixedSize()
                    .padding(.trailing, 6)
            } else {
                Image(systemName: waits ? "exclamationmark.circle.fill" : "checkmark.circle.fill")
                    .font(.body)
                    .foregroundStyle(waits ? AgentStatus.blocked.color : AgentStatus.done.color)
                Text(waits ? String(localized: "\(agentName) needs you") : String(localized: "\(agentName) is done"))
                    .font(.footnote.weight(.medium))
                    .foregroundStyle(Theme.Text.primary)
                    .lineLimit(1)
                Spacer(minLength: 0)
                Button {
                    dismiss()
                } label: {
                    Text("Back to Chat")
                        .font(.footnote.weight(.semibold))
                        .foregroundStyle(Theme.Palette.primaryForeground)
                        .padding(.horizontal, 12)
                        .padding(.vertical, 5)
                        .background(Theme.Text.primary, in: Capsule())
                }
                .buttonStyle(.pressable)
                .accessibilityIdentifier("bubbleWrapBack")
            }
        }
        .padding(.leading, 10)
        .padding(.trailing, 4)
        .frame(height: 36)
        // Waiting on the reader, the strip takes the colour of "needs you"
        // in the agents list, so it reads from the corner of an eye that is
        // on the bubbles.
        .background(AgentStatus.blocked.color.opacity(waits ? 0.12 : 0), in: Capsule())
        .overlay(Capsule().strokeBorder(waits ? AgentStatus.blocked.color.opacity(0.5) : Theme.Surface.separator, lineWidth: 1))
        .animation(Motion.settle, value: working)
        .animation(Motion.settle, value: waits)
    }

    /// Waiting on the reader: herdr calls the agent blocked, or the chat holds its question.
    private var waits: Bool {
        #if DEBUG
        if devAsk { return true }
        #endif
        return needsYou || (!working && status == .blocked)
    }
}

/// The working bar's hint: a small glass tip rising off Alma's animation.
struct BubbleWrapTip: View {
    /// Where its tail is, from its leading edge: past the rounded end, on
    /// the flat of the bottom edge, so the hint's leading edge lines up
    /// with the working bar's.
    static let tailX: CGFloat = 26
    let open: () -> Void
    @AppStorage(AgentGame.storageKey) private var game: AgentGame = .bubbles
    @Environment(\.colorScheme) private var scheme
    @Environment(\.displayScale) private var scale

    var body: some View {
        Button(action: open) {
            HStack(spacing: 6) {
                Image(systemName: game.symbol)
                    .font(.caption)
                    .foregroundStyle(Theme.Text.secondary)
                Text(game.tip)
                    .font(.caption)
                    .foregroundStyle(Theme.Text.primary)
                    .lineLimit(1)
                Image(systemName: "chevron.right")
                    .font(.caption2.weight(.semibold))
                    .foregroundStyle(Theme.Text.tertiary)
            }
            .padding(.leading, 9)
            .padding(.trailing, 10)
            .padding(.top, 6)
            .padding(.bottom, 6 + TipShape.tail)
            .contentShape(TipShape())
        }
        .buttonStyle(.pressable)
        .floatingChrome(TipShape(), interactive: false)
        .fixedSize()
        // The art is loaded once; start while the game is only offered.
        .task(id: "\(game)-\(scheme)") {
            switch game {
            case .bubbles: _ = await BubbleArt.make(dark: scheme == .dark, scale: scale)
            case .firewood: await Task.detached(priority: .utility) { FirewoodArt.warm() }.value
            }
        }
        .accessibilityIdentifier("bubbleWrapTip")
    }
}

/// A capsule with a small tail under its leading end, pointing down at Alma.
/// One outline, the tail grown out of the flat of the bottom edge: drawn
/// as a capsule plus a separate tail, the glass ringed each piece with its
/// own rim and a seam showed where they met, worst where the tail sat in
/// the capsule's rounded end.
private struct TipShape: Shape {
    static let tail: CGFloat = 5
    /// Half the tail's base.
    static let base: CGFloat = 6

    func path(in rect: CGRect) -> Path {
        let b = rect.maxY - Self.tail, r = (b - rect.minY) / 2
        // Kept on the flat even when large type makes the ends rounder.
        let x = min(max(rect.minX + BubbleWrapTip.tailX, rect.minX + r + Self.base + 1), rect.maxX - r - Self.base - 1)
        var p = Path()
        p.move(to: CGPoint(x: rect.minX + r, y: rect.minY))
        p.addLine(to: CGPoint(x: rect.maxX - r, y: rect.minY))
        p.addArc(tangent1End: CGPoint(x: rect.maxX, y: rect.minY), tangent2End: CGPoint(x: rect.maxX, y: rect.minY + r), radius: r)
        p.addArc(tangent1End: CGPoint(x: rect.maxX, y: b), tangent2End: CGPoint(x: rect.maxX - r, y: b), radius: r)
        p.addLine(to: CGPoint(x: x + Self.base, y: b))
        p.addQuadCurve(to: CGPoint(x: x, y: rect.maxY), control: CGPoint(x: x + 2, y: b + 1))
        p.addQuadCurve(to: CGPoint(x: x - Self.base, y: b), control: CGPoint(x: x - 2, y: b + 1))
        p.addLine(to: CGPoint(x: rect.minX + r, y: b))
        p.addArc(tangent1End: CGPoint(x: rect.minX, y: b), tangent2End: CGPoint(x: rect.minX, y: b - r), radius: r)
        p.addArc(tangent1End: CGPoint(x: rect.minX, y: rect.minY), tangent2End: CGPoint(x: rect.minX + r, y: rect.minY), radius: r)
        p.closeSubpath()
        return p
    }
}

// MARK: - The film

private struct BubbleFilm: UIViewRepresentable {
    /// Bumped for a new sheet.
    let fresh: Int
    /// Rolled up into a tube, to be wrung.
    @Binding var rolled: Bool
    let sound: PopSound
    let onCount: (_ popped: Int, _ count: Int) -> Void
    let onPop: () -> Void

    func makeUIView(context: Context) -> BubbleFilmView {
        let v = BubbleFilmView()
        v.sound = sound
        v.fresh = fresh
        return v
    }

    func updateUIView(_ v: BubbleFilmView, context: Context) {
        v.onCount = onCount
        v.onPop = onPop
        let rolled = $rolled
        v.onRolled = { rolled.wrappedValue = $0 }
        if v.rolledUp != rolled.wrappedValue { v.setRolled(rolled.wrappedValue, notify: false) }
        if v.fresh != fresh {
            v.fresh = fresh
            // Not inside the view update: the count it reports back is
            // state, and SwiftUI drops state set during an update.
            DispatchQueue.main.async { v.newSheet() }
        }
    }
}

final class BubbleFilmView: UIView {
    struct Bubble {
        var center: CGPoint
        var seed: UInt64
        var popped = false
        /// When the finger came down on it; nil while not held.
        var pressedAt: CFTimeInterval?
        /// How long it holds before it gives (seconds).
        var need: CFTimeInterval = 0.15
        /// How flat it is, 0...1.
        var squeeze: CGFloat = 0
        let layer = CALayer()
    }

    nonisolated static let radius: CGFloat = 18
    static let gap: CGFloat = 6
    /// Shorter than this is a graze, and the bubble springs back.
    static let graze: CFTimeInterval = 0.045
    /// A finger rolling across the film bursts every bubble whose middle
    /// it passes this close to, however fast it goes.
    static let core: CGFloat = radius * 0.6
    nonisolated static let levels = 8

    var sound: PopSound?
    var fresh = 0
    var onCount: ((Int, Int) -> Void)?
    var onPop: (() -> Void)?

    private var bubbles: [Bubble] = []
    private var sheet = CALayer()
    private var grid: (cols: Int, rows: Int) = (0, 0)
    private var held: [ObjectIdentifier: Int] = [:]
    /// How close each finger has come to the middle of the bubble it holds.
    private var nearest: [ObjectIdentifier: CGFloat] = [:]
    private var link: CADisplayLink?
    private var art: BubbleArt?
    private let press = UIImpactFeedbackGenerator(style: .soft)
    private let burst = UIImpactFeedbackGenerator(style: .rigid)
    private var refilling = false

    // Rolled up: the film curls into a tube along its width, and wringing
    // it (the phone turned, or two fingers moved apart up and down) pops
    // what's squeezed too tight.
    private(set) var rolledUp = false
    var onRolled: ((Bool) -> Void)?
    /// How far it's rolled, 0 flat ... 1 a tube.
    private var roll: CGFloat = 0
    private var rollFrom: CGFloat = 0
    private var rollStart: CFTimeInterval = 0
    /// The tube turned about its axis, and the right end against the left.
    private var spin: CGFloat = 0
    private var twist: CGFloat = 0
    /// Wringing done so far; a bubble gives when it passes its own limit.
    private var strain: CGFloat = 0
    private var limits: [CGFloat] = []
    /// Bubbles that have given and are waiting their turn to sound.
    private var cracking: [Int] = []
    private var nextCrack: CFTimeInterval = 0
    private var lastWring: CFTimeInterval = 0
    private var lastTick: CFTimeInterval = 0
    private var fingers: [ObjectIdentifier: CGPoint] = [:]
    private let motion = CMMotionManager()
    private let body = CALayer()
    private let bodyShape = CAShapeLayer()
    static let maxTwist: CGFloat = 2.4
    static let rollTime: CFTimeInterval = 0.45

    init() {
        super.init(frame: .zero)
        isMultipleTouchEnabled = true
        body.actions = ["backgroundColor": NSNull(), "bounds": NSNull(), "position": NSNull(), "hidden": NSNull()]
        bodyShape.actions = ["path": NSNull()]
        body.mask = bodyShape
        body.isHidden = true
        layer.addSublayer(body)
        layer.addSublayer(sheet)
        // Claims drags that start on the film, so the sheet doesn't pull
        // down while a finger rolls from one bubble to the next.
        let hold = UIPanGestureRecognizer(target: nil, action: nil)
        hold.cancelsTouchesInView = false
        hold.delaysTouchesEnded = false
        addGestureRecognizer(hold)
        registerForTraitChanges([UITraitUserInterfaceStyle.self]) { (self: BubbleFilmView, _: UITraitCollection) in
            self.art = nil
            self.redraw()
        }
        isAccessibilityElement = true
        accessibilityTraits = .allowsDirectInteraction
        accessibilityLabel = String(localized: "Bubble Wrap")
        accessibilityCustomActions = [
            UIAccessibilityCustomAction(name: String(localized: "Wring")) { [weak self] _ in
                guard let self, self.rolledUp else { return false }
                self.wring(to: self.twist >= 0 ? -1.6 : 1.6)
                return true
            },
        ]
    }

    required init?(coder: NSCoder) { fatalError() }

    override func layoutSubviews() {
        super.layoutSubviews()
        let fit = Self.grid(for: bounds.size)
        guard bounds.width > 0, bounds.height > 0 else { return }
        if fit != grid || bubbles.isEmpty {
            grid = fit
            sheet.removeFromSuperlayer()
            sheet = makeSheet(resume: true)
            layer.addSublayer(sheet)
            report()
            save()
        }
        sheet.frame = bounds
        body.frame = bounds
        bodyShape.frame = bounds
        redraw()
        shape()
        #if DEBUG
        devPlay()
        #endif
    }

    private var devHold = false

    #if DEBUG
    private var devPlayed = false
    /// ALMA_DEV_BUBBLES=open,play: some bubbles popped and two held down
    /// part way, for a still; =open,all: every one popped, so a new sheet
    /// comes in.
    private func devPlay() {
        let dev = ProcessInfo.processInfo.environment["ALMA_DEV_BUBBLES"] ?? ""
        guard !devPlayed, !bubbles.isEmpty, dev.contains("play") || dev.contains("all") || dev.contains("twist") else { return }
        devPlayed = true
        if dev.contains("twist") {
            // ALMA_DEV_BUBBLES=twist: rolled up and wrung, then held twisted
            // for a still.
            Task { @MainActor in
                try? await Task.sleep(for: .seconds(1))
                setRolled(true, notify: true)
                try? await Task.sleep(for: .seconds(0.8))
                for k in 0..<5 {
                    wring(to: k % 2 == 0 ? Self.maxTwist : -Self.maxTwist)
                    try? await Task.sleep(for: .seconds(0.5))
                }
                devHold = true
                wring(to: 1.9)
            }
            return
        }
        Task { @MainActor in
            try? await Task.sleep(for: .seconds(1))
            var g = SeededRandom(seed: 42)
            for i in bubbles.indices where dev.contains("all") || g.next() < 0.35 { pop(i) }
            if dev.contains("play"), let art {
                for (i, sq) in [(bubbles.count / 2, 0.55), (bubbles.count / 2 + 3, 1.0)] where !bubbles[i].popped {
                    bubbles[i].squeeze = sq
                    paint(bubbles[i], art)
                }
            }
        }
    }
    #endif

    // MARK: Sheets

    static func grid(for size: CGSize) -> (cols: Int, rows: Int) {
        let r = radius, pitch = 2 * r + gap, rowH = pitch * 0.866
        let cols = Int(floor((size.width - 12 - 2 * r - pitch / 2) / pitch)) + 1
        let rows = Int(floor((size.height - 12 - 2 * r) / rowH)) + 1
        return (max(cols, 1), max(rows, 1))
    }

    /// The sheet in hand, kept so it's the same one next time: which
    /// bubbles are gone and the seed their crinkles come from.
    struct Saved: Codable {
        var cols: Int
        var rows: Int
        var seed: UInt64
        var popped: [Int]
    }

    static let savedKey = "agentGames.bubbles.sheet"

    static func loadSaved() -> Saved? {
        guard let data = UserDefaults.standard.data(forKey: savedKey) else { return nil }
        return try? JSONDecoder().decode(Saved.self, from: data)
    }

    private var sheetSeed: UInt64 = 0

    private func save() {
        let s = Saved(cols: grid.cols, rows: grid.rows, seed: sheetSeed, popped: bubbles.indices.filter { bubbles[$0].popped })
        if let data = try? JSONEncoder().encode(s) { UserDefaults.standard.set(data, forKey: Self.savedKey) }
    }

    private func makeSheet(resume: Bool = false) -> CALayer {
        let s = CALayer()
        s.frame = bounds
        let r = Self.radius, pitch = 2 * r + Self.gap, rowH = pitch * 0.866
        let used = CGFloat(grid.cols - 1) * pitch + pitch / 2 + 2 * r
        let left = (bounds.width - used) / 2 + r
        let top = (bounds.height - CGFloat(grid.rows - 1) * rowH) / 2
        let saved = resume ? Self.loadSaved().flatMap { $0.cols == grid.cols && $0.rows == grid.rows ? $0 : nil } : nil
        sheetSeed = saved?.seed ?? UInt64.random(in: 1...UInt64.max)
        let gone = Set(saved?.popped ?? [])
        bubbles = []
        for j in 0..<grid.rows {
            for i in 0..<grid.cols {
                let n = UInt64(j * grid.cols + i)
                var b = Bubble(center: CGPoint(x: left + CGFloat(i) * pitch + (j % 2 == 1 ? pitch / 2 : 0), y: top + CGFloat(j) * rowH),
                               seed: (sheetSeed ^ (n &* 0x9E37_79B9_7F4A_7C15)) >> 7)
                b.popped = gone.contains(Int(n))
                b.layer.bounds = CGRect(x: 0, y: 0, width: BubbleArt.box, height: BubbleArt.box)
                b.layer.position = b.center
                b.layer.contentsScale = traitCollection.displayScale
                b.layer.actions = ["contents": NSNull(), "position": NSNull(), "bounds": NSNull()]
                s.addSublayer(b.layer)
                bubbles.append(b)
            }
        }
        held = [:]
        limits = bubbles.map { b in
            // Each bubble's share of the wringing it takes: those in the
            // middle of the tube, where it's squeezed most, give first.
            var g = SeededRandom(seed: b.seed | 1)
            _ = g.next()
            let u = (b.center.x - left + r) / max(used, 1)
            return (0.3 + 12.7 * g.next()) * (0.7 + 1.2 * abs(u - 0.5))
        }
        strain = 0
        cracking = []
        return s
    }

    /// The used sheet slides up and away and a new one is pushed up under it.
    func newSheet() {
        guard bounds.height > 0 else { return }
        if rolledUp || roll > 0 {
            rolledUp = false
            roll = 0
            spin = 0
            twist = 0
            stopMotion()
            onRolled?(false)
        }
        let old = sheet
        sheet = makeSheet()
        layer.addSublayer(sheet)
        redraw()
        report()
        save()
        let h = bounds.height
        let curve = CAMediaTimingFunction(controlPoints: 0.23, 1, 0.32, 1)
        CATransaction.begin()
        CATransaction.setAnimationDuration(UIAccessibility.isReduceMotionEnabled ? 0 : 0.42)
        CATransaction.setAnimationTimingFunction(curve)
        CATransaction.setCompletionBlock { old.removeFromSuperlayer() }
        let out = CABasicAnimation(keyPath: "position.y")
        out.fromValue = h / 2
        out.toValue = -h / 2
        old.position.y = -h / 2
        old.add(out, forKey: "out")
        let into = CABasicAnimation(keyPath: "position.y")
        into.fromValue = h * 1.5
        into.toValue = h / 2
        sheet.add(into, forKey: "in")
        if UIAccessibility.isReduceMotionEnabled {
            old.removeFromSuperlayer()
        }
        CATransaction.commit()
        shape()
        refilling = false
    }

    private func report() {
        onCount?(bubbles.filter(\.popped).count, bubbles.count)
    }

    // MARK: Drawing

    private func redraw() {
        let dark = traitCollection.userInterfaceStyle == .dark, scale = traitCollection.displayScale
        let film = BubbleArt.film(dark: dark).cgColor
        body.backgroundColor = film
        layer.backgroundColor = roll > 0 ? nil : film
        if let art = BubbleArt.cached(dark: dark, scale: scale) {
            apply(art)
            return
        }
        // First time in this look: the pictures are shaded off the main
        // thread, and the bubbles fade in when they're ready.
        Task { @MainActor [weak self] in
            let art = await BubbleArt.make(dark: dark, scale: scale)
            guard let self, (self.traitCollection.userInterfaceStyle == .dark) == dark else { return }
            let fade = CATransition()
            fade.type = .fade
            fade.duration = 0.18
            self.sheet.add(fade, forKey: "art")
            self.apply(art)
        }
    }

    private func apply(_ art: BubbleArt) {
        self.art = art
        for b in bubbles { paint(b, art) }
    }

    private func paint(_ b: Bubble, _ art: BubbleArt) {
        if b.popped {
            b.layer.contents = art.popped(seed: b.seed)
        } else {
            let level = Int((b.squeeze * CGFloat(Self.levels - 1)).rounded())
            b.layer.contents = art.intact(seed: b.seed, level: level)
        }
    }

    // MARK: Touch

    private func index(at p: CGPoint) -> Int? {
        let r = Self.radius + 3
        return bubbles.firstIndex { !$0.popped && hypot($0.center.x - p.x, $0.center.y - p.y) <= r }
    }

    override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent?) {
        if rolledUp {
            for t in touches { fingers[ObjectIdentifier(t)] = t.location(in: self) }
            sound?.prime()
            burst.prepare()
            return
        }
        for t in touches { take(t, at: t.location(in: self)) }
    }

    override func touchesMoved(_ touches: Set<UITouch>, with event: UIEvent?) {
        if rolledUp {
            turn(touches)
            return
        }
        for t in touches {
            let key = ObjectIdentifier(t)
            let from = t.previousLocation(in: self), p = t.location(in: self)
            // A quick finger skips past whole bubbles between two samples:
            // each one it rolled over bursts, in the order it crossed them.
            var rolled: [(i: Int, along: CGFloat)] = []
            for i in bubbles.indices where !bubbles[i].popped && held[key] != i {
                let c = bubbles[i].center
                guard hypot(c.x - p.x, c.y - p.y) > Self.radius + 3 else { continue }
                let (d, along) = Self.distance(c, from, p)
                if d <= Self.core { rolled.append((i, along)) }
            }
            for r in rolled.sorted(by: { $0.along < $1.along }) { pop(r.i) }

            let under = index(at: p)
            if let cur = held[key] {
                let near = min(nearest[key] ?? .infinity, Self.distance(bubbles[cur].center, from, p).d)
                nearest[key] = near
                if under == cur { continue }
                if near <= Self.core {
                    // Rolled over its middle: it gives as the finger leaves.
                    held.removeValue(forKey: key)
                    nearest.removeValue(forKey: key)
                    pop(cur)
                } else {
                    release(key, burst: false)
                }
            }
            if under != nil { take(t, at: p) }
        }
    }

    /// How far `c` is from the segment `a`–`b`, and where along it (0...1)
    /// it comes nearest.
    private static func distance(_ c: CGPoint, _ a: CGPoint, _ b: CGPoint) -> (d: CGFloat, along: CGFloat) {
        let dx = b.x - a.x, dy = b.y - a.y, len2 = dx * dx + dy * dy
        let along = len2 > 0 ? max(0, min(1, ((c.x - a.x) * dx + (c.y - a.y) * dy) / len2)) : 0
        return (hypot(a.x + along * dx - c.x, a.y + along * dy - c.y), along)
    }

    override func touchesEnded(_ touches: Set<UITouch>, with event: UIEvent?) {
        for t in touches { fingers.removeValue(forKey: ObjectIdentifier(t)) }
        for t in touches { release(ObjectIdentifier(t), burst: true) }
    }

    override func touchesCancelled(_ touches: Set<UITouch>, with event: UIEvent?) {
        for t in touches { fingers.removeValue(forKey: ObjectIdentifier(t)) }
        for t in touches { release(ObjectIdentifier(t), burst: false) }
    }

    /// On the tube: one finger up or down turns it; two fingers, one on
    /// each side, moved opposite ways wring it.
    private func turn(_ touches: Set<UITouch>) {
        let moved = Dictionary(touches.map { (ObjectIdentifier($0), $0.location(in: self)) }, uniquingKeysWith: { a, _ in a })
        var delta: [(x: CGFloat, dy: CGFloat)] = []
        for (k, was) in fingers {
            let now = moved[k] ?? was
            delta.append((now.x, now.y - was.y))
            fingers[k] = now
        }
        guard !delta.isEmpty else { return }
        let r = tubeRadius
        let mean = delta.map(\.dy).reduce(0, +) / CGFloat(delta.count)
        spin += mean / r
        if delta.count >= 2 {
            let sorted = delta.sorted { $0.x < $1.x }
            wring(to: twist + (sorted.last!.dy - sorted.first!.dy) / r)
        }
        animate()
        shape()
    }

    private func take(_ t: UITouch, at p: CGPoint) {
        guard let i = index(at: p), bubbles[i].pressedAt == nil else { return }
        held[ObjectIdentifier(t)] = i
        nearest[ObjectIdentifier(t)] = hypot(bubbles[i].center.x - p.x, bubbles[i].center.y - p.y)
        bubbles[i].pressedAt = CACurrentMediaTime()
        bubbles[i].need = .random(in: 0.08...0.26)
        press.impactOccurred(intensity: 0.35)
        burst.prepare()
        sound?.prime()
        animate()
    }

    @discardableResult
    private func release(_ key: ObjectIdentifier, burst popIt: Bool) -> Bool {
        nearest.removeValue(forKey: key)
        guard let i = held.removeValue(forKey: key), i < bubbles.count, let at = bubbles[i].pressedAt else { return false }
        bubbles[i].pressedAt = nil
        if popIt && CACurrentMediaTime() - at >= Self.graze {
            pop(i)
            return true
        }
        animate()
        return false
    }

    private func pop(_ i: Int, wrung: Bool = false) {
        guard !bubbles[i].popped else { return }
        bubbles[i].popped = true
        bubbles[i].pressedAt = nil
        held = held.filter { $0.value != i }
        burst.impactOccurred(intensity: wrung ? .random(in: 0.45...0.8) : .random(in: 0.75...1))
        sound?.pop(volume: wrung ? .random(in: 0.45...0.85) : 1)
        if let art {
            let fade = CATransition()
            fade.type = .fade
            fade.duration = 0.11
            bubbles[i].layer.add(fade, forKey: "pop")
            paint(bubbles[i], art)
        }
        onPop?()
        report()
        save()
        if !refilling, bubbles.allSatisfy(\.popped) {
            refilling = true
            Task { @MainActor [weak self] in
                try? await Task.sleep(for: .milliseconds(650))
                guard let self, self.refilling else { return }
                if self.rolledUp {
                    // Wrung out: open it to show, then a new one.
                    self.setRolled(false, notify: true)
                    try? await Task.sleep(for: .milliseconds(900))
                    guard self.refilling else { return }
                }
                self.newSheet()
                Haptics.selection()
            }
        }
    }

    // MARK: Frames

    private func animate() {
        guard link == nil else { return }
        let l = CADisplayLink(target: self, selector: #selector(tick))
        l.add(to: .main, forMode: .common)
        link = l
    }

    @objc private func tick() {
        let now = CACurrentMediaTime()
        var busy = rolledUp || roll > 0 || !cracking.isEmpty
        let dt = CGFloat(min(0.05, lastTick > 0 ? now - lastTick : 1.0 / 60))
        lastTick = now
        stepRoll(now, dt)
        for i in bubbles.indices where !bubbles[i].popped {
            let before = bubbles[i].squeeze
            if let at = bubbles[i].pressedAt {
                let t = min(1, (now - at) / bubbles[i].need)
                bubbles[i].squeeze = 1 - pow(1 - CGFloat(t), 4)
                busy = true
                if t >= 1 { pop(i); continue }
            } else if bubbles[i].squeeze > 0 {
                // Springs back.
                bubbles[i].squeeze = max(0, bubbles[i].squeeze - 0.2)
                busy = true
            }
            if bubbles[i].squeeze != before, let art { paint(bubbles[i], art) }
        }
        if !busy {
            link?.invalidate()
            link = nil
            lastTick = 0
        }
    }

    override func willMove(toWindow newWindow: UIWindow?) {
        super.willMove(toWindow: newWindow)
        if newWindow == nil {
            link?.invalidate()
            link = nil
            lastTick = 0
            stopMotion()
        } else if rolledUp {
            startMotion()
            animate()
        }
    }

    // MARK: Rolled up

    private var tubeRadius: CGFloat {
        let rowH = (2 * Self.radius + Self.gap) * 0.866
        return max(CGFloat(grid.rows), 3) * rowH / (2 * .pi)
    }

    func setRolled(_ on: Bool, notify: Bool) {
        guard on != rolledUp else { return }
        rolledUp = on
        rollFrom = roll
        rollStart = CACurrentMediaTime()
        fingers = [:]
        if on {
            // Whatever was held lets go: the tube is wrung, not pressed.
            for k in Array(held.keys) { release(k, burst: false) }
            spin = 0
            twist = 0
            startMotion()
            sound?.prime()
        } else {
            stopMotion()
            devHold = false
            // Unwinds the shortest way round.
            spin = spin.remainder(dividingBy: 2 * .pi)
        }
        if notify { onRolled?(on) }
        animate()
    }

    /// Turns to `t`; only tightening wrings, so letting go and twisting
    /// back the other way squeezes again from flat.
    private func wring(to t: CGFloat) {
        let new = max(-Self.maxTwist, min(Self.maxTwist, t))
        let tighter = (new >= 0) == (twist >= 0) ? max(0, abs(new) - abs(twist)) : abs(new)
        twist = new
        lastWring = CACurrentMediaTime()
        guard rolledUp, tighter > 0 else { return }
        strain += tighter
        var gave: [Int] = []
        for i in bubbles.indices where !bubbles[i].popped && i < limits.count && limits[i] <= strain && !cracking.contains(i) {
            gave.append(i)
        }
        cracking.append(contentsOf: gave.shuffled())
        if !gave.isEmpty { animate() }
    }

    private func startMotion() {
        guard motion.isDeviceMotionAvailable, !motion.isDeviceMotionActive else { return }
        motion.deviceMotionUpdateInterval = 1.0 / 60
        motion.startDeviceMotionUpdates()
    }

    private func stopMotion() {
        if motion.isDeviceMotionActive { motion.stopDeviceMotionUpdates() }
    }

    private func stepRoll(_ now: CFTimeInterval, _ dt: CGFloat) {
        let target: CGFloat = rolledUp ? 1 : 0
        if roll != target {
            if UIAccessibility.isReduceMotionEnabled {
                roll = target
            } else {
                let t = min(1, (now - rollStart) / Self.rollTime)
                roll = rollFrom + (target - rollFrom) * Self.inOut(CGFloat(t))
                if t >= 1 { roll = target }
            }
            if roll == 0 { spin = 0; twist = 0 }
            layer.backgroundColor = roll > 0 ? nil : body.backgroundColor
        }
        if rolledUp {
            // The phone turned like a wheel, or tipped about the tube, wrings it.
            if let rate = motion.deviceMotion?.rotationRate {
                let a = abs(rate.z) >= abs(rate.x) ? rate.z : -rate.x
                let live = abs(a) - 0.35
                if live > 0 { wring(to: twist + CGFloat(live * (a > 0 ? 1 : -1)) * 1.4 * dt) }
            }
            if !devHold, now - lastWring > 0.4, twist != 0 {
                // Let go: it unwinds.
                twist *= exp(-dt * 4)
                if abs(twist) < 0.005 { twist = 0 }
            }
        }
        if !cracking.isEmpty, now >= nextCrack {
            let i = cracking.removeFirst()
            pop(i, wrung: true)
            nextCrack = now + .random(in: 0.012...0.045)
        }
        shape()
    }

    /// Strong ease-in-out, cubic-bezier(.77, 0, .175, 1).
    private static func inOut(_ x: CGFloat) -> CGFloat {
        let (x1, y1, x2, y2): (CGFloat, CGFloat, CGFloat, CGFloat) = (0.77, 0, 0.175, 1)
        func bez(_ t: CGFloat, _ a: CGFloat, _ b: CGFloat) -> CGFloat {
            let u = 1 - t
            return 3 * u * u * t * a + 3 * u * t * t * b + t * t * t
        }
        var lo: CGFloat = 0, hi: CGFloat = 1
        for _ in 0..<24 {
            let mid = (lo + hi) / 2
            if bez(mid, x1, x2) < x { lo = mid } else { hi = mid }
        }
        return bez((lo + hi) / 2, y1, y2)
    }

    /// Places the bubbles and the backing for how far it's rolled: each
    /// row bends round a circle as the curl tightens, so flat is flat and
    /// fully rolled is a tube as long as the sheet is wide.
    private func shape() {
        guard bounds.width > 0, !bubbles.isEmpty else { return }
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        defer { CATransaction.commit() }
        if roll <= 0 {
            for b in bubbles where b.layer.transform.m22 != 1 || b.layer.isHidden || b.layer.position != b.center {
                b.layer.position = b.center
                b.layer.transform = CATransform3DIdentity
                b.layer.isHidden = false
                b.layer.opacity = 1
            }
            body.isHidden = true
            return
        }
        let R = tubeRadius, k = roll / R, cy = bounds.midY
        let left = bubbles.first?.center.x ?? 0, right = bubbles.map(\.center.x).max() ?? bounds.width
        let span = max(right - left, 1)
        let turn = spin * roll * roll
        /// How much the waist pulls in at the middle when wrung.
        let pinch = 0.16 * abs(twist) / Self.maxTwist * roll
        func waist(_ u: CGFloat) -> CGFloat { 1 - pinch * sin(.pi * max(0, min(1, u))) }
        for b in bubbles {
            let u = (b.center.x - left) / span
            let s = b.center.y - cy
            let phi = s * k + (turn + twist * (u - 0.5)) * roll
            let y = cy + sin(phi) / k * waist(u)
            let facing = cos(phi)
            b.layer.position = CGPoint(x: b.center.x, y: y)
            b.layer.isHidden = facing < 0.04
            b.layer.transform = CATransform3DMakeScale(1, max(0.04, facing) * (0.9 + 0.1 * waist(u)), 1)
            b.layer.opacity = Float(min(1, facing / 0.3))
        }
        // The backing: as tall as the curl reaches, pinched to the waist.
        let flatHalf = bounds.height / 2
        let reach = min(.pi / 2, CGFloat(grid.rows) * (2 * Self.radius + Self.gap) * 0.866 / 2 * k)
        let curled = sin(reach) / k + Self.radius * 0.6
        let half = curled + (flatHalf - curled) * (1 - roll) * (1 - roll)
        let corner = min(14, half) * roll
        let path = CGMutablePath()
        let x0: CGFloat = 0, x1 = bounds.width, steps = 24
        func edge(_ i: Int) -> (x: CGFloat, h: CGFloat) {
            let x = x0 + (x1 - x0) * CGFloat(i) / CGFloat(steps)
            return (x, half * waist((x - left) / span))
        }
        path.move(to: CGPoint(x: x0 + corner, y: cy - edge(0).h))
        for i in 1...steps { let e = edge(i); path.addLine(to: CGPoint(x: min(e.x, x1 - corner), y: cy - e.h)) }
        path.addQuadCurve(to: CGPoint(x: x1, y: cy - edge(steps).h + corner), control: CGPoint(x: x1, y: cy - edge(steps).h))
        path.addLine(to: CGPoint(x: x1, y: cy + edge(steps).h - corner))
        path.addQuadCurve(to: CGPoint(x: x1 - corner, y: cy + edge(steps).h), control: CGPoint(x: x1, y: cy + edge(steps).h))
        for i in stride(from: steps - 1, through: 0, by: -1) { let e = edge(i); path.addLine(to: CGPoint(x: max(e.x, x0 + corner), y: cy + e.h)) }
        path.addQuadCurve(to: CGPoint(x: x0, y: cy + edge(0).h - corner), control: CGPoint(x: x0, y: cy + edge(0).h))
        path.addLine(to: CGPoint(x: x0, y: cy - edge(0).h + corner))
        path.addQuadCurve(to: CGPoint(x: x0 + corner, y: cy - edge(0).h), control: CGPoint(x: x0, y: cy - edge(0).h))
        path.closeSubpath()
        bodyShape.path = path
        body.isHidden = false
    }
}

// MARK: - Art

/// Bubble pictures: photographs of real bubble wrap, intact and popped,
/// shot on a flat colour and keyed out to the least opacity that gives the
/// photo back, so the film's own backing shows through them in either look.
/// Two sheets in `AgentGames/`; a squeezed bubble is drawn from an
/// intact one, lower and wider with a dent under the finger. Drawn once per
/// look, off the main thread, and kept.
final class BubbleArt: @unchecked Sendable {
    /// Sprite cells are 192px with the bubble 75px in radius.
    static let box: CGFloat = BubbleFilmView.radius * 192 / 75
    let dark: Bool
    let scale: CGFloat
    /// The flat film between bubbles over its backing.
    let film: UIColor
    /// Per photo, per squeeze level.
    let intact: [[CGImage]]
    let poppedArt: [CGImage]

    @MainActor private static var cache: [String: BubbleArt] = [:]
    @MainActor private static var making: [String: Task<BubbleArt, Never>] = [:]

    @MainActor static func cached(dark: Bool, scale: CGFloat) -> BubbleArt? { cache[key(dark, scale)] }

    @MainActor static func make(dark: Bool, scale: CGFloat) async -> BubbleArt {
        let k = key(dark, scale)
        if let hit = cache[k] { return hit }
        let task = making[k] ?? Task.detached(priority: .userInitiated) { BubbleArt(dark: dark, scale: scale) }
        making[k] = task
        let art = await task.value
        cache[k] = art
        making[k] = nil
        return art
    }

    private static func key(_ dark: Bool, _ scale: CGFloat) -> String { "\(dark)-\(scale)" }

    func popped(seed: UInt64) -> CGImage? {
        poppedArt.isEmpty ? nil : poppedArt[Int(seed % UInt64(poppedArt.count))]
    }

    func intact(seed: UInt64, level: Int) -> CGImage? {
        guard !intact.isEmpty else { return nil }
        let film = intact[Int((seed >> 9) % UInt64(intact.count))]
        return film[min(max(level, 0), film.count - 1)]
    }

    /// The backing seen through the flat film: a printed sheet with a fine
    /// grid of lighter dots, as a pattern colour.
    static func film(dark: Bool) -> UIColor {
        let f: (CGFloat, CGFloat, CGFloat) = dark ? (0.180, 0.236, 0.310) : (0.409, 0.551, 0.676)
        let g: (CGFloat, CGFloat, CGFloat) = dark ? (0.211, 0.267, 0.341) : (0.471, 0.613, 0.738)
        let pitch: CGFloat = 10, dot: CGFloat = 2.3
        let format = UIGraphicsImageRendererFormat()
        format.opaque = true
        let tile = UIGraphicsImageRenderer(size: CGSize(width: pitch, height: pitch), format: format).image { ctx in
            UIColor(red: f.0, green: f.1, blue: f.2, alpha: 1).setFill()
            ctx.fill(CGRect(x: 0, y: 0, width: pitch, height: pitch))
            UIColor(red: g.0, green: g.1, blue: g.2, alpha: 1).setFill()
            ctx.cgContext.fillEllipse(in: CGRect(x: pitch / 2 - dot, y: pitch / 2 - dot, width: dot * 2, height: dot * 2))
        }
        return UIColor(patternImage: tile)
    }

    /// The cells of a sprite sheet in the app's `AgentGames` folder: four
    /// across, as many rows as it has.
    static func sheet(_ name: String) -> [CGImage] {
        guard let url = Bundle.main.url(forResource: name, withExtension: "webp", subdirectory: "AgentGames"),
              let src = CGImageSourceCreateWithURL(url as CFURL, nil),
              let image = CGImageSourceCreateImageAtIndex(src, 0, nil) else { return [] }
        let cell = image.width / 4
        return (0..<(4 * (image.height / cell))).compactMap { k in
            image.cropping(to: CGRect(x: (k % 4) * cell, y: (k / 4) * cell, width: cell, height: cell))
        }
    }

    private init(dark: Bool, scale: CGFloat) {
        self.dark = dark
        self.scale = scale
        film = Self.film(dark: dark)
        let side = Int(ceil(Self.box * scale))
        intact = Self.sheet("intact").map { photo in
            (0..<BubbleFilmView.levels).compactMap { level in
                Self.draw(photo, side: side, press: CGFloat(level) / CGFloat(BubbleFilmView.levels - 1))
            }
        }
        poppedArt = Self.sheet("popped").compactMap { Self.draw($0, side: side, press: 0) }
    }

    /// A photo at the sprite's size; pressed (0...1) it sinks: a little
    /// wider and fainter, its highlights going flat, with a soft dent where
    /// the finger is.
    private static func draw(_ photo: CGImage, side: Int, press p: CGFloat) -> CGImage? {
        guard let ctx = CGContext(data: nil, width: side, height: side, bitsPerComponent: 8, bytesPerRow: 0,
                                  space: CGColorSpace(name: CGColorSpace.sRGB)!,
                                  bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else { return nil }
        ctx.interpolationQuality = .high
        let s = CGFloat(side), k = 1 + 0.05 * p
        ctx.setAlpha(1 - 0.22 * p)
        ctx.draw(photo, in: CGRect(x: s * (1 - k) / 2, y: s * (1 - k) / 2, width: s * k, height: s * k))
        if p > 0 {
            ctx.setAlpha(1)
            ctx.setBlendMode(.sourceAtop)
            let r = s * 75 / 192, c = CGPoint(x: s / 2, y: s / 2)
            let colors = [UIColor(white: 0, alpha: 0.28 * p).cgColor, UIColor(white: 0, alpha: 0).cgColor] as CFArray
            if let g = CGGradient(colorsSpace: CGColorSpace(name: CGColorSpace.sRGB), colors: colors, locations: [0, 1]) {
                ctx.drawRadialGradient(g, startCenter: c, startRadius: 0, endCenter: c, endRadius: r * 0.75, options: [])
            }
        }
        return ctx.makeImage()
    }
}

struct SeededRandom {
    var state: UInt64
    init(seed: UInt64) { state = seed == 0 ? 0x9E37_79B9_7F4A_7C15 : seed }
    /// 0..<1
    mutating func next() -> CGFloat {
        state ^= state << 13
        state ^= state >> 7
        state ^= state << 17
        return CGFloat(state >> 11) / CGFloat(1 << 53)
    }
}

// MARK: - Sound

/// The games' sounds. A bubble's pop is recorded: twelve real pops of bubble
/// wrap (`AgentGames/pop01…12.wav`, cut from CC0 recordings on Freesound —
/// "Bubble wrap" by Macif and "Popping Bubble Wrap" by Dwums96), because a
/// real pop is an instant crack, bright around 6–8 kHz, gone to -20 dB in
/// two or three milliseconds, then a faint plastic tail, and nothing made up
/// from noise or a tone sounded like it. The rest are made up at start. The
/// axe biting is a hard click and the ring of
/// the round's wood; a split adds the crackle of fibres tearing; a round set
/// on the block is a dull knock. The swing is air rushing past the head, a
/// blow that glances is a bright skid, and a stick landing in the yard is a
/// short hollow clack. Each one a little different every time.
/// Ambient audio: it obeys the silent switch and mixes with music.
@MainActor
final class PopSound {
    enum Kind: CaseIterable { case pop, chop, split, knock, swish, glance, clatter }

    private let engine = AVAudioEngine()
    private var players: [AVAudioPlayerNode] = []
    private var buffers: [Kind: [AVAudioPCMBuffer]] = [:]
    private var next = 0
    private var running = false
    private let format = AVAudioFormat(standardFormatWithSampleRate: 44_100, channels: 1)!

    func start() {
        guard !running else { return }
        let session = AVAudioSession.sharedInstance()
        // Only take over the default; a chat reading aloud keeps its own.
        if session.category == .soloAmbient {
            try? session.setCategory(.ambient, options: [.mixWithOthers])
        }
        try? session.setActive(true, options: [])
        if buffers.isEmpty {
            buffers[.pop] = (1...12).compactMap { Self.recorded(String(format: "pop%02d", $0), format) }
            buffers[.chop] = (0..<6).compactMap { _ in Self.wood(format, kind: .chop) }
            buffers[.split] = (0..<4).compactMap { _ in Self.wood(format, kind: .split) }
            buffers[.knock] = (0..<4).compactMap { _ in Self.wood(format, kind: .knock) }
            buffers[.swish] = (0..<4).compactMap { _ in Self.swish(format) }
            buffers[.glance] = (0..<4).compactMap { _ in Self.glance(format) }
            buffers[.clatter] = (0..<6).compactMap { _ in Self.clatter(format) }
        }
        if players.isEmpty {
            for _ in 0..<6 {
                let p = AVAudioPlayerNode()
                engine.attach(p)
                engine.connect(p, to: engine.mainMixerNode, format: format)
                players.append(p)
            }
        }
        do {
            try engine.start()
            players.forEach { $0.play() }
            running = true
        } catch {
            running = false
        }
    }

    /// The engine can stop under us (a call, a route change).
    func prime() {
        if !running || !engine.isRunning { running = false; start() }
    }

    /// A softer one for the crackle of a wrung tube.
    func pop(volume: Float = 1) { play(.pop, volume: volume) }
    func chop() { play(.chop) }
    func split() { play(.split) }
    func knock() { play(.knock) }
    func swish() { play(.swish) }
    func glance() { play(.glance) }
    func clatter() { play(.clatter) }

    private func play(_ kind: Kind, volume: Float = 1) {
        prime()
        guard running, let buf = buffers[kind]?.randomElement() else { return }
        let p = players[next % players.count]
        next &+= 1
        p.volume = volume
        p.scheduleBuffer(buf, at: nil, options: .interrupts)
        if !p.isPlaying { p.play() }
    }

    func stop() {
        guard running else { return }
        players.forEach { $0.stop() }
        engine.stop()
        running = false
    }

    /// RBJ biquad.
    private struct Biquad {
        var b0 = 0.0, b1 = 0.0, b2 = 0.0, a1 = 0.0, a2 = 0.0
        var x1 = 0.0, x2 = 0.0, y1 = 0.0, y2 = 0.0

        static func bandPass(_ f0: Double, q: Double, rate: Double) -> Biquad {
            let w0 = 2 * Double.pi * f0 / rate, alpha = sin(w0) / (2 * q), a0 = 1 + alpha
            return Biquad(b0: alpha / a0, b1: 0, b2: -alpha / a0, a1: -2 * cos(w0) / a0, a2: (1 - alpha) / a0)
        }

        static func highPass(_ f0: Double, rate: Double) -> Biquad {
            let w0 = 2 * Double.pi * f0 / rate, alpha = sin(w0) / (2 * 0.707), a0 = 1 + alpha, c = cos(w0)
            return Biquad(b0: (1 + c) / 2 / a0, b1: -(1 + c) / a0, b2: (1 + c) / 2 / a0, a1: -2 * c / a0, a2: (1 - alpha) / a0)
        }

        /// The same filter with new coefficients, keeping its state, so a
        /// sweep doesn't click.
        func carrying(_ old: Biquad) -> Biquad {
            var b = self
            (b.x1, b.x2, b.y1, b.y2) = (old.x1, old.x2, old.y1, old.y2)
            return b
        }

        mutating func run(_ x: Double) -> Double {
            let y = b0 * x + b1 * x1 + b2 * x2 - a1 * y1 - a2 * y2
            x2 = x1; x1 = x; y2 = y1; y1 = y
            return y
        }
    }

    private static func buffer(_ format: AVAudioFormat, seconds: Double, gain: Float, _ fill: (Int, Double) -> Double) -> AVAudioPCMBuffer? {
        let rate = format.sampleRate
        let frames = AVAudioFrameCount(rate * seconds)
        guard let buf = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: frames), let out = buf.floatChannelData?[0] else { return nil }
        buf.frameLength = frames
        var peak: Float = 0
        for i in 0..<Int(frames) {
            let s = Float(fill(i, Double(i) / rate))
            out[i] = s
            peak = max(peak, abs(s))
        }
        if peak > 0 {
            for i in 0..<Int(frames) { out[i] *= gain / peak }
        }
        // A short fade at the end so nothing clicks.
        let tail = Int(rate * 0.005)
        for k in 0..<tail { out[Int(frames) - 1 - k] *= Float(k) / Float(tail) }
        return buf
    }

    /// A recording in `AgentGames/`, read into the players' format.
    private static func recorded(_ name: String, _ format: AVAudioFormat) -> AVAudioPCMBuffer? {
        guard let url = Bundle.main.url(forResource: name, withExtension: "wav", subdirectory: "AgentGames"),
              let file = try? AVAudioFile(forReading: url, commonFormat: .pcmFormatFloat32, interleaved: false),
              file.processingFormat.sampleRate == format.sampleRate, file.processingFormat.channelCount == format.channelCount,
              let buf = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: AVAudioFrameCount(file.length)),
              (try? file.read(into: buf)) != nil
        else { return nil }
        return buf
    }

    /// The axe coming down: noise through a band that rises and swells as
    /// the head speeds up, cut off where it meets the wood.
    private static func swish(_ format: AVAudioFormat) -> AVAudioPCMBuffer? {
        let rate = format.sampleRate
        let seconds = 0.16
        let f0 = Double.random(in: 380...520), f1 = Double.random(in: 1300...1800)
        var bp = Biquad.bandPass(f0, q: 1.1, rate: rate)
        var low = 0.0
        return buffer(format, seconds: seconds, gain: 0.32) { i, t in
            let u = t / seconds
            if i % 64 == 0 { bp = Biquad.bandPass(f0 * pow(f1 / f0, u), q: 1.1, rate: rate).carrying(bp) }
            low += (Double.random(in: -1...1) - low) * 0.5
            // Up as it speeds through the air, gone in the last few ms.
            let env = pow(u, 1.6) * (u > 0.94 ? max(0, (1 - u) / 0.06) : 1)
            return bp.run(low) * env
        }
    }

    /// The edge skidding off: a bright click, a thin ring, a little scrape.
    private static func glance(_ format: AVAudioFormat) -> AVAudioPCMBuffer? {
        let rate = format.sampleRate
        var click = Biquad.highPass(3000, rate: rate)
        var scrape = Biquad.bandPass(.random(in: 3200...4200), q: 2.5, rate: rate)
        let ring = Double.random(in: 1900...2400)
        var phase = 0.0, phase2 = 0.0
        return buffer(format, seconds: 0.2, gain: 0.5) { _, t in
            phase += 2 * Double.pi * ring / rate
            phase2 += 2 * Double.pi * ring * 2.76 / rate
            var s = click.run(Double.random(in: -1...1) * exp(-t / 0.001)) * 1.4
            s += (sin(phase) * 0.35 + sin(phase2) * 0.15) * exp(-t / 0.05)
            s += scrape.run(Double.random(in: -1...1)) * 0.5 * exp(-t / 0.03)
            return s
        }
    }

    /// A split stick landing on hard ground: a dry, hollow clack, higher
    /// and shorter than the block's knock.
    private static func clatter(_ format: AVAudioFormat) -> AVAudioPCMBuffer? {
        let rate = format.sampleRate
        let base = Double.random(in: 380...560)
        let modes: [(f: Double, a: Double, d: Double)] = [
            (base, 1.0, 0.03), (base * Double.random(in: 2.6...2.9), 0.5, 0.018), (base * Double.random(in: 5.2...5.8), 0.25, 0.01),
        ]
        var phases = modes.map { _ in Double.random(in: 0...(2 * .pi)) }
        var click = Biquad.highPass(1500, rate: rate)
        return buffer(format, seconds: 0.12, gain: .random(in: 0.3...0.42)) { _, t in
            var s = click.run(Double.random(in: -1...1) * exp(-t / 0.002)) * 0.9
            for (k, m) in modes.enumerated() {
                phases[k] += 2 * Double.pi * m.f / rate
                s += sin(phases[k]) * m.a * exp(-t / m.d) * 0.5
            }
            return s
        }
    }

    /// A blow on wood: the click of contact, the round's body ringing in a
    /// few inharmonic modes, the block's low thud under it; for a split, the
    /// fibres giving way in a crackle that trails off.
    private static func wood(_ format: AVAudioFormat, kind: Kind) -> AVAudioPCMBuffer? {
        let rate = format.sampleRate
        let soft = kind == .knock
        let base = soft ? Double.random(in: 150...190) : Double.random(in: 210...280)
        let modes: [(f: Double, a: Double, d: Double)] = [
            (base, 1.0, soft ? 0.05 : 0.07),
            (base * Double.random(in: 2.3...2.5), 0.6, soft ? 0.03 : 0.045),
            (base * Double.random(in: 4.1...4.6), 0.35, 0.025),
            (base * Double.random(in: 6.8...7.6), 0.2, 0.015),
        ]
        var phases = modes.map { _ in Double.random(in: 0...(2 * .pi)) }
        var click = Biquad.highPass(soft ? 900 : 2200, rate: rate)
        var crackle = Biquad.bandPass(.random(in: 1800...2600), q: 0.9, rate: rate)
        let thud0 = soft ? 95.0 : Double.random(in: 70...90)
        var thudPhase = 0.0
        let seconds = kind == .split ? 0.42 : soft ? 0.18 : 0.26
        return buffer(format, seconds: seconds, gain: soft ? 0.45 : kind == .split ? 0.95 : 0.85) { _, t in
            var s = click.run(Double.random(in: -1...1) * exp(-t / (soft ? 0.003 : 0.0015))) * (soft ? 0.6 : 1.6)
            for (k, m) in modes.enumerated() {
                phases[k] += 2 * Double.pi * m.f / rate
                s += sin(phases[k]) * m.a * exp(-t / m.d) * 0.5
            }
            thudPhase += 2 * Double.pi * thud0 / rate
            s += sin(thudPhase) * (soft ? 0.9 : 0.6) * exp(-t / (soft ? 0.04 : 0.05))
            if kind == .split, t > 0.004 {
                // Sparse grains, thinning out, as the halves tear apart.
                let density = 0.06 * exp(-(t - 0.004) / 0.09)
                let grain = Double.random(in: 0...1) < density ? Double.random(in: -1...1) : 0
                s += crackle.run(grain * 6 + Double.random(in: -1...1) * 0.25 * exp(-t / 0.05)) * 1.4
            }
            return s
        }
    }
}
