// The rail at a conversation's right edge: a tick for each message the
// reader sent, the one being read lit. Hold it and a card shows the message
// under the finger, the ticks nearest it swelling; letting go lands the
// conversation on that message. Alma's chats and herdr agents both have it.

import SwiftUI
import UIKit

struct TurnRailMark: Identifiable, Equatable {
    let id: String
    /// What the card shows: the message on one line.
    let text: String

    init(id: String, text: String) {
        self.id = id
        let line = text.split(whereSeparator: \.isWhitespace).joined(separator: " ")
        self.text = line.isEmpty ? String(localized: "Attachment") : String(line.prefix(400))
    }
}

/// Where each sent message sits in the reading area, kept off the view's
/// state: rows report on every scroll frame, and only a different message
/// being read redraws anything.
final class TurnRailTracker {
    private var tops: [String: CGFloat] = [:]
    /// Where each mark is on the rail, kept for the marks it was made of.
    /// Every row's report on every scroll frame walked the whole rail, and
    /// a weeks-long agy loop's has thousands of marks (X: @Orz_C); only the
    /// rows laid out are looked at now.
    private var positions: [String: Int] = [:]
    private var positionsOf: (count: Int, first: String?, last: String?) = (0, nil, nil)

    /// The message being read: the last one whose top is above the upper
    /// part of the reading area; at the end, the last one in view. A top
    /// that is not finite is a row that left the lazy stack: its place is
    /// forgotten. Kept, a row laid out once far below kept that old top
    /// after a jump took the conversation past it, and the lit tick stayed
    /// on the message before it whatever was read (Discord: Been).
    func report(_ id: String, top: CGFloat, marks: [TurnRailMark], viewport: CGFloat, atEnd: Bool) -> Int? {
        if top.isFinite {
            tops[id] = top
        } else {
            tops[id] = nil
        }
        return current(marks: marks, viewport: viewport, atEnd: atEnd)
    }

    func current(marks: [TurnRailMark], viewport: CGFloat, atEnd: Bool) -> Int? {
        guard !marks.isEmpty, viewport > 0 else { return nil }
        let line = atEnd ? viewport : viewport * 0.4
        if positionsOf.count != marks.count || positionsOf.first != marks.first?.id || positionsOf.last != marks.last?.id {
            positions.removeAll(keepingCapacity: true)
            for (i, m) in marks.enumerated() where positions[m.id] == nil { positions[m.id] = i }
            positionsOf = (marks.count, marks.first?.id, marks.last?.id)
        }
        // The rows laid out, in rail order: the last whose top is above the
        // line, before the first one below it.
        let laidOut = tops.compactMap { id, y in positions[id].map { (i: $0, y: y) } }.sorted { $0.i < $1.i }
        var found: Int?
        for row in laidOut {
            if row.y <= line { found = row.i } else { break }
        }
        let first = laidOut.first?.i
        // Above the first message laid out is the reply to the one before
        // it, which may be one not loaded yet.
        return found ?? max(0, (first ?? 0) - 1)
    }
}

extension View {
    /// Reports a sent message's top to the rail, and `.nan` when its row
    /// leaves the lazy stack; other rows report nothing.
    @ViewBuilder
    func turnRailProbe(_ id: String?, in space: String, report: @escaping (String, CGFloat) -> Void) -> some View {
        if let id {
            onGeometryChange(for: CGFloat.self) { $0.frame(in: .named(space)).minY.rounded() } action: { report(id, $0) }
                .onDisappear { report(id, .nan) }
        } else {
            self
        }
    }
}

/// How a finger takes hold of the rail: by resting a moment on the strip at
/// its edge, as a scroll indicator is grabbed. The strip used to take every
/// touch that landed on it, so a right thumb scrolling a long conversation
/// near the edge picked a message and jumped there on lifting (Discord:
/// Been). A finger that moves before the hold is up scrolls, as anywhere
/// else; a hold that is up first takes the touch from the scroll.
///
/// The press is the window's, not the scroll view's: on an iPhone Duo the
/// system's floating bar stands along the window's right edge, and its
/// touch area reaches over the rail's ticks, so a finger on them landed in
/// the bar, never in the conversation, and no hold there did anything
/// (reported by the user, twice). It takes touches that land in the
/// conversation or in the bars of the page it is on; never ones in a sheet
/// or menu laid over it.
@MainActor
final class TurnRailGrip: NSObject, UIGestureRecognizerDelegate {
    static let hold: TimeInterval = 0.22
    private weak var scroll: UIScrollView?
    private var press: UILongPressGestureRecognizer?
    /// A view laid over the rail's box (`TurnRailAnchor`): touches are
    /// read in it. The box used to be SwiftUI's `.global` frame, which is
    /// only read again when SwiftUI lays the rail out; a page UIKit moved
    /// without resizing it (pushed onto the iPhone Duo's split view, the
    /// sidebar sliding away) kept the frame it had mid-slide, the strip
    /// sat off the screen, and no hold on the rail did anything.
    weak var anchor: UIView?
    /// The rail's size, and the strip a finger takes it by, in its box.
    var size: CGSize = .zero
    var strip: CGRect = .null
    /// The press, at a place in the rail's box.
    var onPress: ((UIGestureRecognizer.State, CGPoint) -> Void)?

    /// The scroll view the rail is over (a `ScrollViewFinder` in its content).
    func attach(_ s: UIScrollView) {
        scroll = s
    }

    /// The press goes to the window the rail is in, and leaves it with the rail.
    func place() {
        let window = anchor?.window
        guard press?.view !== window else { return }
        if let press { press.view?.removeGestureRecognizer(press) }
        guard let window else { return }
        let p = press ?? UILongPressGestureRecognizer(target: self, action: #selector(pressed(_:)))
        p.minimumPressDuration = Self.hold
        p.allowableMovement = 10
        p.delegate = self
        window.addGestureRecognizer(p)
        press = p
    }

    isolated deinit {
        if let press { press.view?.removeGestureRecognizer(press) }
    }

    func gestureRecognizer(_ g: UIGestureRecognizer, shouldReceive touch: UITouch) -> Bool {
        guard let anchor, let window = anchor.window, let scroll, onPress != nil, !strip.isNull,
              strip.contains(touch.location(in: anchor)), let view = touch.view,
              view.isDescendant(of: scroll) || Self.inBar(view, beside: scroll, in: window)
        else { return false }
        self.touch = touch
        return true
    }

    /// The view is in a bar of the page the conversation is on: under the
    /// same top view of the window (a sheet or menu has its own).
    private static func inBar(_ view: UIView, beside scroll: UIView, in window: UIWindow) -> Bool {
        func top(_ v: UIView) -> UIView? { sequence(first: v, next: \.superview).first { $0.superview === window } }
        guard let root = top(view), root === top(scroll) else { return false }
        return sequence(first: view, next: \.superview).contains {
            $0 is UINavigationBar || $0 is UIToolbar || String(describing: type(of: $0)).contains("FloatingBar")
        }
    }

    /// A button under the strip — the "Collapse all" at the end of a turn's
    /// "N tools used" bar, a tool's row — took the touch on landing, and its
    /// SwiftUI recognizers kept the hold waiting for them, so it never began
    /// there: the rail's last ticks, over the latest turn's bar, would hardly
    /// take a finger, and the lift tapped the button (Discord: Been). The
    /// hold runs beside them, and when it is up it cancels them first. The
    /// scroll still goes first: a finger that moves before the hold is up
    /// scrolls.
    func gestureRecognizerShouldBegin(_ g: UIGestureRecognizer) -> Bool {
        for other in touch?.gestureRecognizers ?? [] where other !== g && other.isEnabled && other !== scroll?.panGestureRecognizer && other !== scroll?.pinchGestureRecognizer {
            other.isEnabled = false
            other.isEnabled = true
        }
        return true
    }

    func gestureRecognizer(_ g: UIGestureRecognizer, shouldRecognizeSimultaneouslyWith other: UIGestureRecognizer) -> Bool {
        other !== scroll?.panGestureRecognizer && other !== scroll?.pinchGestureRecognizer
    }

    /// The finger the press is following.
    private weak var touch: UITouch?

    @objc private func pressed(_ g: UILongPressGestureRecognizer) {
        switch g.state {
        // Held: the scroll lets go of the finger until it lifts.
        case .began: scroll?.panGestureRecognizer.isEnabled = false
        case .ended, .cancelled, .failed: scroll?.panGestureRecognizer.isEnabled = true
        default: break
        }
        onPress?(g.state, g.location(in: anchor))
    }
}

struct TurnRail: View {
    let marks: [TurnRailMark]
    /// The message being read.
    let current: Int?
    /// The finger on the rail (true) and off it again: the conversation's
    /// own drag handling leaves a rail drag alone.
    var hold: (Bool) -> Void = { _ in }
    let grip: TurnRailGrip
    let jump: (String) -> Void

    @State private var pick: Int?
    @State private var fingerY: CGFloat?
    /// Which way the last pick moved (1 down the rail), so the card's text
    /// leaves the way the finger went.
    @State private var direction: CGFloat = 1
    /// A swipe that began on the rail went sideways: it was never meant
    /// for the rail, which lets go of it until the finger lifts.
    @State private var dropped = false
    /// Where the hold took the rail.
    @State private var grabbed: CGPoint = .zero
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private static let gap: CGFloat = 15
    private static let edge: CGFloat = 4
    private static let tick: CGFloat = 6
    private static let litTick: CGFloat = 11
    private static let swell: CGFloat = 18
    private static let reach: CGFloat = 26
    private static let touchWidth: CGFloat = 30
    /// pt to the left, at least twice the way along the rail, that make a
    /// touch a sideways swipe rather than the rail's.
    private static let sideways: CGFloat = 14
    private static let cardHeight: CGFloat = 112
    private static let radius: CGFloat = 18
    private static var glass: Bool { if #available(iOS 26.1, *) { true } else { false } }

    private static let enter = Animation.timingCurve(0.23, 1, 0.32, 1, duration: 0.22)
    private static let leave = Animation.timingCurve(0.23, 1, 0.32, 1, duration: 0.15)
    private static let glide = Animation.timingCurve(0.77, 0, 0.175, 1, duration: 0.18)

    var body: some View {
        GeometryReader { box in
            let rail = railFrame(box.size)
            ZStack(alignment: .topLeading) {
                ticks(rail, box.size)
                if let pick, marks.indices.contains(pick) {
                    card(pick, rail, box.size)
                        .transition(reduceMotion ? .opacity : .opacity.combined(with: .scale(scale: 0.95, anchor: .trailing)))
                }
                touchArea(rail, box.size)
            }
            .animation(pick == nil ? Self.leave : Self.enter, value: pick == nil)
        }
        .background { TurnRailAnchor(grip: grip) }
        .onGeometryChange(for: CGSize.self) { $0.size } action: {
            grip.size = $0
            arm()
        }
        .onChange(of: marks) { arm() }
        .onAppear { arm() }
        .sensoryFeedback(.selection, trigger: pick) { _, new in new != nil }
        #if DEBUG
        // ALMA_DEV_TURN_RAIL=<index>: the card open on that message;
        // ALMA_DEV_TURN_RAIL_JUMP=<index>: a moment in, a jump to it.
        .onAppear {
            let env = ProcessInfo.processInfo.environment
            if let i = env["ALMA_DEV_TURN_RAIL"].flatMap(Int.init), marks.indices.contains(i) { pick = i }
            if let i = env["ALMA_DEV_TURN_RAIL_JUMP"].flatMap(Int.init), marks.indices.contains(i) {
                let id = marks[i].id
                Task { @MainActor in
                    try? await Task.sleep(for: .seconds(2))
                    jump(id)
                }
            }
        }
        #endif
    }

    // MARK: Layout

    /// The rail's span: a tick every 15pt, centred in the reading area,
    /// closer together when there are more than fit. It stays clear of the
    /// scroll-to-end arrow in the corner below it.
    private func railFrame(_ size: CGSize) -> (top: CGFloat, step: CGFloat) {
        // Mid-rotation the box can be empty or not yet sized.
        guard size.height.isFinite, size.height > 0 else { return (0, 0) }
        let room = max(size.height - 160, 40)
        let n = CGFloat(max(marks.count - 1, 1))
        let step = min(Self.gap, room / n)
        let span = step * CGFloat(marks.count - 1)
        return ((size.height - span) / 2, step)
    }

    private func y(_ i: Int, _ rail: (top: CGFloat, step: CGFloat)) -> CGFloat {
        rail.top + CGFloat(i) * rail.step
    }

    private func index(at y: CGFloat, _ rail: (top: CGFloat, step: CGFloat)) -> Int {
        let at = ((y - rail.top) / rail.step).rounded()
        guard rail.step > 0, at.isFinite, !marks.isEmpty else { return 0 }
        return min(marks.count - 1, max(0, Int(max(-1, min(at, CGFloat(marks.count))))))
    }

    // MARK: Ticks

    /// Past this many marks the ticks are drawn in one canvas, the lit one
    /// alone a view of its own (it glides). A view a tick, a weeks-long agy
    /// loop's thousands of them were laid out again on every update of the
    /// chat, and the phone lagged and ran hot (X: @Orz_C).
    static let viewTicks = 80

    @ViewBuilder
    private func ticks(_ rail: (top: CGFloat, step: CGFloat), _ size: CGSize) -> some View {
        if marks.count > Self.viewTicks {
            drawnTicks(rail, size)
        } else {
            tickViews(rail, size)
        }
    }

    private func drawnTicks(_ rail: (top: CGFloat, step: CGFloat), _ size: CGSize) -> some View {
        let lit = pick ?? current
        let thin = rail.step < 5
        let height: CGFloat = thin ? 1.5 : 2
        let finger = fingerY
        let count = marks.count
        let color = Theme.Text.primary
        let near: (CGFloat) -> CGFloat = { ty in
            finger.map { f in
                let d = (ty - f) / Self.reach
                return exp(-d * d)
            } ?? 0
        }
        let litY = lit.map { y($0, rail) }
        let litWidth = Self.litTick + Self.swell * (litY.map(near) ?? 0)
        return ZStack(alignment: .topLeading) {
            Canvas { context, _ in
                // The ones the finger leaves alone in one path; past a few
                // hundred, ticks closer than half a point add nothing.
                var plain = Path()
                var lastY = -CGFloat.infinity
                for i in 0..<count where i != lit {
                    let ty = y(i, rail)
                    let n = near(ty)
                    let width = Self.tick + Self.swell * n
                    let rect = CGRect(x: size.width - Self.edge - width, y: ty - height / 2, width: width, height: height)
                    if n > 0.01 {
                        context.fill(Path(roundedRect: rect, cornerRadius: height / 2), with: .color(color.opacity(0.28 + 0.5 * Double(n))))
                    } else if ty - lastY >= 0.5 {
                        plain.addRoundedRect(in: rect, cornerSize: CGSize(width: height / 2, height: height / 2))
                        lastY = ty
                    }
                }
                context.fill(plain, with: .color(color.opacity(0.28)))
            }
            if let litY {
                Capsule()
                    .fill(color.opacity(0.95))
                    .frame(width: litWidth, height: height)
                    .position(x: size.width - Self.edge - litWidth / 2, y: litY)
                    .animation(reduceMotion ? nil : Self.glide, value: lit)
            }
        }
        .allowsHitTesting(false)
    }

    private func tickViews(_ rail: (top: CGFloat, step: CGFloat), _ size: CGSize) -> some View {
        let lit = pick ?? current
        let thin = rail.step < 5
        return ForEach(Array(marks.indices), id: \.self) { i in
            let ty = y(i, rail)
            // Near the finger the ticks swell, as a Dock does.
            let near: CGFloat = fingerY.map { f in
                let d = (ty - f) / Self.reach
                return exp(-d * d)
            } ?? 0
            let on = i == lit
            let width = (on ? Self.litTick : Self.tick) + Self.swell * near
            Capsule()
                .fill(Theme.Text.primary.opacity(on ? 0.95 : 0.28 + 0.5 * Double(near)))
                .frame(width: width, height: thin ? 1.5 : 2)
                .position(x: size.width - Self.edge - width / 2, y: ty)
        }
        .animation(reduceMotion ? nil : .timingCurve(0.23, 1, 0.32, 1, duration: 0.12), value: fingerY)
        .animation(reduceMotion ? nil : Self.glide, value: lit)
        .allowsHitTesting(false)
    }

    // MARK: Card

    /// The message under the finger, its place among them over it; another
    /// card peeks out behind, the next ones in the pile.
    private func card(_ i: Int, _ rail: (top: CGFloat, step: CGFloat), _ size: CGSize) -> some View {
        let width = max(0, min(320, size.width - 16 - Self.edge - Self.litTick - Self.swell - 22))
        let right = size.width - Self.edge - Self.litTick - Self.swell - 14
        let half = Self.cardHeight / 2
        let cy = max(min(max(y(i, rail), half + 14), size.height - half - 8), 0)
        // The ones before it pile up behind, a few at most.
        let pile = min(i, 3)
        let shape = RoundedRectangle(cornerRadius: Self.radius, style: .continuous)
        return ZStack(alignment: .topLeading) {
            // The pile.
            ForEach((0..<pile).reversed(), id: \.self) { k in
                let depth = CGFloat(k + 1)
                Color.clear
                    .floatingChrome(shape, interactive: false, clear: !Self.glass)
                    .opacity(0.6 - 0.12 * Double(k))
                    .scaleEffect(x: 1 - 0.035 * depth, y: 1, anchor: .top)
                    .offset(y: -6 * depth)
                    .transition(.opacity)
            }
            Color.clear
                .floatingChrome(shape, interactive: false, clear: !Self.glass)
                .shadow(color: Theme.shade(0.12), radius: 14, y: 5)
            VStack(alignment: .leading, spacing: 6) {
                Text("\(i + 1) / \(marks.count)")
                    .font(.caption2.monospacedDigit())
                    .foregroundStyle(Theme.Text.secondary)
                    .contentTransition(.numericText(value: Double(i)))
                Text(marks[i].text)
                    .font(.subheadline)
                    .foregroundStyle(Theme.Text.primary)
                    .lineLimit(4)
                    .multilineTextAlignment(.leading)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .id(i)
                    .transition(reduceMotion ? .opacity : .asymmetric(
                        insertion: .offset(y: 12 * direction).combined(with: .opacity),
                        removal: .offset(y: -12 * direction).combined(with: .opacity)))
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 13)
            .clipped()
        }
        .frame(width: width, height: Self.cardHeight)
        .position(x: right - width / 2, y: cy)
        .animation(reduceMotion ? nil : Self.glide, value: cy)
        .animation(reduceMotion ? nil : Self.enter, value: i)
        .animation(reduceMotion ? nil : Self.glide, value: pile)
        .allowsHitTesting(false)
    }

    // MARK: Touch

    /// The strip a finger takes the rail by, in the rail's box: well past
    /// its first and last ticks (a hold there picks the end one), clear of
    /// the scroll-to-end arrow below. It used to reach 18pt past them, so a
    /// finger a little below the last ticks scrolled the conversation instead.
    private static func strip(_ size: CGSize, count: Int) -> CGRect {
        guard size.height.isFinite, size.height > 0, count > 1 else { return .null }
        let room = max(size.height - 160, 40)
        let step = min(gap, room / CGFloat(count - 1))
        let span = step * CGFloat(count - 1)
        let railTop = (size.height - span) / 2
        let top = max(railTop - 44, 0)
        let bottom = max(min(railTop + span + 44, size.height - 64), top + span)
        return CGRect(x: size.width - touchWidth, y: top, width: touchWidth, height: max(bottom - top, 0))
    }

    /// Hands the grip where the strip is and what a press on it does.
    private func arm() {
        grip.strip = Self.strip(grip.size, count: marks.count)
        grip.onPress = { state, at in press(state, at) }
    }

    private func press(_ state: UIGestureRecognizer.State, _ at: CGPoint) {
        let rail = railFrame(grip.size)
        switch state {
        case .began:
            dropped = false
            grabbed = at
            hold(true)
            fingerY = at.y
            pick = index(at: at.y, rail)
        case .changed:
            if dropped { return }
            // Sideways, not along the rail: let go without a jump (Discord:
            // Been: a swipe to the left by the rail jumped the conversation
            // to whatever message the finger had landed on).
            let dx = at.x - grabbed.x, dy = at.y - grabbed.y
            if dx < -Self.sideways, abs(dx) > 2 * abs(dy) {
                dropped = true
                fingerY = nil
                pick = nil
                return
            }
            fingerY = at.y
            let i = index(at: at.y, rail)
            if i != pick {
                if let pick { direction = i > pick ? 1 : -1 }
                pick = i
            }
        case .ended, .cancelled, .failed:
            let to = state == .ended && !dropped ? pick : nil
            let wasHeld = pick != nil || dropped
            dropped = false
            fingerY = nil
            pick = nil
            if let to, marks.indices.contains(to) { jump(marks[to].id) }
            guard wasHeld else { return }
            // After the conversation's own drag has seen this touch end, so
            // it cannot take the lift for its own.
            Task { @MainActor in
                try? await Task.sleep(for: .milliseconds(120))
                hold(false)
            }
        default:
            break
        }
    }

    /// What VoiceOver reads and adjusts; fingers go through the grip.
    private func touchArea(_ rail: (top: CGFloat, step: CGFloat), _ size: CGSize) -> some View {
        let strip = Self.strip(size, count: marks.count)
        let frame = strip.isNull ? CGRect(x: size.width - Self.touchWidth, y: 0, width: Self.touchWidth, height: 0) : strip
        return Color.clear
            .frame(width: frame.width, height: frame.height)
            .position(x: frame.midX, y: frame.midY)
            .allowsHitTesting(false)
            .accessibilityElement()
            .accessibilityLabel("Your Messages")
            .accessibilityIdentifier("turnRail")
            .accessibilityValue(current.map { "\($0 + 1) / \(marks.count)" } ?? "")
            .accessibilityAdjustableAction { d in
                let now = current ?? marks.count - 1
                let to = d == .increment ? min(now + 1, marks.count - 1) : max(now - 1, 0)
                if to != now { jump(marks[to].id) }
            }
    }
}

/// The rail's box as a UIKit view, for the grip to read touches in.
private struct TurnRailAnchor: UIViewRepresentable {
    let grip: TurnRailGrip

    final class Anchor: UIView {
        weak var grip: TurnRailGrip?
        override func didMoveToWindow() {
            super.didMoveToWindow()
            if grip?.anchor === self { grip?.place() }
        }
    }

    func makeUIView(context: Context) -> Anchor {
        let v = Anchor()
        v.isUserInteractionEnabled = false
        v.grip = grip
        grip.anchor = v
        grip.place()
        return v
    }

    func updateUIView(_ v: Anchor, context: Context) {
        v.grip = grip
        grip.anchor = v
        grip.place()
    }

    /// Gone with its rail: the grip takes no touch until another rail is
    /// laid out. Only its own: a rail shown again while the last one fades
    /// out has already handed the grip its own anchor, and a clear on the
    /// old one's way out left the new one dead.
    static func dismantleUIView(_ v: Anchor, coordinator: ()) {
        if let grip = v.grip, grip.anchor === v { grip.anchor = nil; grip.place() }
    }
}

extension View {
    /// The turn rail over a conversation, when it has two messages sent or
    /// more. The scroll view's own indicator gives way to it: both sat at the
    /// same edge, and a finger there could take the indicator for the rail.
    func turnRail(_ marks: [TurnRailMark], current: Int?, hidden: Bool = false, grip: TurnRailGrip, hold: @escaping (Bool) -> Void = { _ in }, jump: @escaping (String) -> Void) -> some View {
        let shown = marks.count > 1 && !hidden
        return scrollIndicators(shown ? .hidden : .automatic, axes: .vertical)
            .overlay {
                if shown {
                    TurnRail(marks: marks, current: current, hold: hold, grip: grip, jump: jump)
                        .coordinateSpace(.named("turnRail"))
                        .transition(.opacity)
                }
            }
    }
}

extension TurnRailMark {
    /// A long thread's rail: `loaded`, the marks of the messages held (the
    /// latest part of the path), over `all`, every message sent on the path
    /// as the Mac lists them. The ones before the first held message it
    /// lists come first; then the held ones, in their order (one it lacks,
    /// sent since it was asked for, stays where it is). A list that has
    /// none of the held ones (another path), or none at all, leaves the held
    /// ones alone.
    static func merged(_ loaded: [TurnRailMark], all: [TurnRailMark]?) -> [TurnRailMark] {
        guard let all, !loaded.isEmpty else { return loaded }
        var pos: [String: Int] = [:]
        for (i, m) in all.enumerated() where pos[m.id] == nil { pos[m.id] = i }
        guard let first = loaded.compactMap({ pos[$0.id] }).min() else { return loaded }
        let held = Set(loaded.map(\.id))
        return all[..<first].filter { !held.contains($0.id) } + loaded
    }
}
