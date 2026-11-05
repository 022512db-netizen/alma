// The personal conversation reads like a messenger, not a work log:
// Alma's words sit in left bubbles and the reader's in right ones, and a
// centered time marks where the day picks up again. Like a person texting,
// she shows no work and no half-written words: a typing bubble while she's
// at it, then each message whole.

import SwiftUI

extension EnvironmentValues {
    /// Set by the personal home: the conversation draws in the messenger look.
    @Entry var personalChat = false
}

/// "Today 07:30" between turns that are far apart.
struct PersonalStamp: View {
    let date: Date

    /// A stamp opens the conversation and any turn after a quiet half hour.
    static func stamped(_ messages: some Collection<ChatMessage>) -> Set<String> {
        var out: Set<String> = []
        var last: Date?
        for m in messages where m.role != .system && !m.metadata.isCompactionSummary && !m.isNoOutputNotice && !m.isHiddenRepeat {
            if last.map({ m.createdAt.timeIntervalSince($0) > 30 * 60 }) ?? true { out.insert(m.id) }
            last = m.createdAt
        }
        return out
    }

    static func label(_ date: Date, now: Date = Date()) -> String {
        let cal = Calendar.current
        let time = date.formatted(date: .omitted, time: .shortened)
        if cal.isDateInToday(date) { return String(localized: "Today \(time)") }
        if cal.isDateInYesterday(date) { return String(localized: "Yesterday \(time)") }
        if let d = cal.dateComponents([.day], from: date, to: now).day, d < 7 {
            return date.formatted(.dateTime.weekday(.wide)) + " " + time
        }
        return date.formatted(.dateTime.month(.abbreviated).day()) + " " + time
    }

    var body: some View {
        Text(Self.label(date))
            .font(.caption.weight(.medium))
            .foregroundStyle(Theme.Personal.mutedOnPage)
            .frame(maxWidth: .infinity)
            .padding(.top, 4)
            .accessibilityAddTraits(.isHeader)
    }
}

/// Alma's bubble: the regular glass, flat on the page. `fill` stretches it
/// to the column, so a card under it (a routine she just made) lines up
/// with it edge to edge.
struct PersonalBubble: ViewModifier {
    var fill = false

    func body(content: Content) -> some View {
        content
            .foregroundStyle(Theme.Personal.ink)
            .padding(.horizontal, 15)
            .padding(.vertical, 10)
            .frame(maxWidth: fill ? .infinity : nil, alignment: .leading)
            .personalGlass(RoundedRectangle(cornerRadius: 20, style: .continuous), .regular, shadow: false)
            .padding(.trailing, 40)
            .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// She's thinking: a little round Alma (her flower clip, dot eyes, pink
/// cheeks) in a small bubble while a turn is under way. Not a loader's even
/// loop: she hops brisk at first, settles the longer she's at it, now and
/// then stops, tilts her head and looks up to think, blinks, and after a
/// beat mutters a word or two beside the bubble.
struct PersonalTyping: View {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.colorScheme) private var colorScheme

    @State private var start = Date()
    @State private var murmur: String?

    var body: some View {
        HStack(spacing: 8) {
            face
                .frame(width: 30, height: 34)
                .padding(.horizontal, 10)
                .frame(height: 38)
                .personalGlass(RoundedRectangle(cornerRadius: 20, style: .continuous), .regular, shadow: false)
            if let murmur {
                Text(murmur)
                    .font(.footnote)
                    .foregroundStyle(Theme.Personal.mutedOnPage)
                    .lineLimit(1)
                    .id(murmur)
                    .transition(.asymmetric(insertion: .opacity.combined(with: .offset(x: -4)), removal: .opacity))
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .animation(.easeInOut(duration: 0.35), value: murmur)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Alma is typing")
        .task(id: reduceMotion) { await mutter() }
    }

    /// Only the canvas redraws per frame; the bubble and the words around it
    /// change a few times a minute at most.
    private var face: some View {
        TimelineView(.animation(minimumInterval: 1 / 30, paused: reduceMotion)) { ctx in
            let pose = reduceMotion ? PersonalTypingClock.Pose.still : PersonalTypingClock.pose(at: ctx.date.timeIntervalSince(start))
            Canvas(opaque: false, rendersAsynchronously: false) { gc, size in
                PersonalTypingFace.draw(pose, in: &gc, size: size, dark: colorScheme == .dark)
            }
        }
    }

    /// A word to herself once the wait is more than a moment, then another
    /// every few seconds — never the same one twice running. Reduced motion
    /// keeps the bubble quiet.
    private func mutter() async {
        murmur = nil
        guard !reduceMotion else { return }
        var bag = PersonalMurmurs.Bag(language: PersonalMurmurs.language())
        var next = PersonalMurmurs.firstDelay
        while !Task.isCancelled {
            let wait = next - Date().timeIntervalSince(start)
            if wait > 0 { try? await Task.sleep(for: .seconds(wait)) }
            if Task.isCancelled { return }
            let elapsed = Date().timeIntervalSince(start)
            murmur = bag.next(late: elapsed > PersonalMurmurs.lateAfter)
            next = elapsed + PersonalMurmurs.interval(after: elapsed, seed: bag.drawn)
        }
    }
}

/// How her orb moves `elapsed` seconds into a wait. Pure, so the pacing is
/// testable: brisk at first, easing to under half speed, with short holds
/// where the orb stops turning and leans a little, as if weighing something.
enum PersonalTypingClock {
    struct Pose: Equatable {
        /// Scale around 1: a slow breath.
        var breath: Double
        /// Head tilt in radians while she stops to think.
        var lean: Double
        /// Height of her hop, as a fraction of her size.
        var hop: Double
        /// Squash on landing: > 1 is wider and shorter.
        var squash: Double
        /// Where her eyes look, each in -1...1 (y < 0 is up).
        var lookX: Double
        var lookY: Double
        /// 0 = eyes open, 1 = shut.
        var blink: Double
        /// 0 = a small smile, 1 = a little "o" while she thinks.
        var hmm: Double

        static let still = Pose(breath: 1, lean: 0, hop: 0, squash: 1, lookX: 0, lookY: 0, blink: 0, hmm: 0)
    }

    /// Pace eases from 1 to `settled` with this time constant (seconds).
    static let settled = 0.45
    static let settleTau = 6.0
    /// No holds in the first stretch: she gets going right away.
    static let firstHold = 6.0

    /// Hold windows `[start, end)` in wall time, up to `limit`. Gaps and
    /// lengths are jittered by a fixed hash, so no two holds feel alike but
    /// every frame agrees about where they are.
    static func holds(until limit: Double) -> [(start: Double, end: Double)] {
        var out: [(Double, Double)] = []
        walkHolds(until: limit) { _, start, end in out.append((start, end)) }
        return out
    }

    /// Calls `body(index, start, end)` for each hold that begins before
    /// `limit`, without allocating — this runs every frame.
    private static func walkHolds(until limit: Double, _ body: (Double, Double, Double) -> Void) {
        var t = firstHold
        var k = 0.0
        while t < limit {
            let length = 0.5 + 0.6 * hash(k, 1.7)
            body(k, t, t + length)
            t += length + 3.5 + 2.5 * hash(k, 4.1)
            k += 1
        }
    }

    /// Wall time spent moving (holds taken out), how deep into a hold
    /// `elapsed` is (0 outside one, eased up to 1 and back), and which way
    /// that hold leans.
    static func moving(_ elapsed: Double) -> (time: Double, hold: Double, side: Double) {
        var paused = 0.0
        var hold = 0.0
        var side = 1.0
        walkHolds(until: elapsed) { k, start, end in
            if elapsed >= end {
                paused += end - start
            } else {
                paused += elapsed - start
                hold = sin((elapsed - start) / (end - start) * .pi)
                side = hash(k, 9.3) < 0.5 ? -1 : 1
            }
        }
        return (elapsed - paused, hold, side)
    }

    static func pose(at elapsed: Double) -> Pose {
        let e = max(0, elapsed)
        let (m, hold, side) = moving(e)
        // Integral of a pace that starts at 1 and decays toward `settled`.
        let paced = settled * m + (1 - settled) * settleTau * (1 - exp(-m / settleTau))
        // Breathing keeps going through holds and slows too: 1.6s → 3.2s.
        let breaths = e / 3.2 + (1 / 1.6 - 1 / 3.2) * 8 * (1 - exp(-e / 8))
        let breath = 1 + 0.035 * sin(breaths * 2 * .pi)
        // Hops: high and quick at first, lower as she settles; none mid-hold.
        let still = 1 - hold
        let height = (0.05 + 0.12 * exp(-m / 8)) * still
        let arc = abs(sin(paced * .pi * 1.7))
        let hop = height * arc
        // Squash just as she lands, more for a bigger hop.
        let squash = 1 + (height / 0.17) * 0.12 * pow(1 - arc, 6)
        // Eyes wander while she works; up and to one side while she thinks.
        let lookX = 0.6 * sin(paced * 0.8) * still + side * 0.5 * hold
        let lookY = 0.2 * sin(paced * 1.3) * still - 0.9 * hold
        return Pose(breath: breath, lean: side * 0.16 * hold, hop: hop, squash: squash,
                    lookX: lookX, lookY: lookY, blink: blink(at: e), hmm: hold)
    }

    /// A blink every 2.4–4s, sometimes a double one. Constant time per frame.
    static func blink(at e: Double) -> Double {
        let period = 3.2
        let k = floor(e / period)
        let first = k * period + 0.8 * hash(k, 3.3) + 0.2
        let length = 0.16
        var t = e - first
        if hash(k, 6.1) < 0.3, t > 0.3 { t -= 0.3 }
        guard t >= 0, t < length else { return 0 }
        return sin(t / length * .pi)
    }

    private static func hash(_ a: Double, _ b: Double) -> Double {
        let s = sin(a * 12.9898 + b * 78.233) * 43758.5453
        return s - floor(s)
    }
}

/// What she says to herself while she works. Short, plain, no pep talk.
enum PersonalMurmurs {
    enum Language: Equatable { case en, zh, ja }

    static let firstDelay = 2.5
    /// After this she's clearly on something longer; the lines change.
    static let lateAfter = 15.0

    static func language(_ preferred: [String] = Locale.preferredLanguages) -> Language {
        let first = preferred.first ?? "en"
        if first.hasPrefix("zh") { return .zh }
        if first.hasPrefix("ja") { return .ja }
        return .en
    }

    static func lines(_ lang: Language, late: Bool) -> [String] {
        switch (lang, late) {
        case (.zh, false): ["嗯…", "我看一下", "稍等", "想想…", "让我理一理"]
        case (.zh, true): ["还在看", "有点绕", "再确认一下", "别急，在弄", "嗯…快了"]
        case (.ja, false): ["うーん…", "ちょっと見てみる", "少し待って", "考え中…", "整理してる"]
        case (.ja, true): ["まだ見てる", "ちょっとややこしい", "もう一回確認", "もう少し", "うん…"]
        case (.en, false): ["Hmm…", "Let me look", "One sec", "Thinking…", "Sorting it out"]
        case (.en, true): ["Still on it", "Bit tricky", "Double-checking", "Hang on", "Hmm, nearly"]
        }
    }

    /// Seconds until the next line: a little quicker at first, slower once
    /// the wait is long, jittered so it never ticks like a clock.
    static func interval(after elapsed: Double, seed: Int) -> Double {
        let base = elapsed > lateAfter ? 5.5 : 3.8
        let s = sin(Double(seed) * 12.9898) * 43758.5453
        return base + 1.6 * (s - floor(s))
    }

    /// Draws every line of a set in shuffled order before any comes back,
    /// and never repeats the line just shown — not even across a reshuffle
    /// or the switch to the later lines.
    struct Bag {
        let language: Language
        private var pending: [String] = []
        private var pendingLate = false
        private(set) var last: String?
        private(set) var drawn = 0

        init(language: Language) { self.language = language }

        mutating func next(late: Bool) -> String {
            if pending.isEmpty || pendingLate != late {
                pending = PersonalMurmurs.lines(language, late: late).shuffled()
                pendingLate = late
                if pending.count > 1, pending.last == last { pending.swapAt(0, pending.count - 1) }
            }
            let line = pending.removeLast()
            last = line
            drawn += 1
            return line
        }
    }
}

/// Drawing for the little Alma in the typing bubble: a soft round body in
/// her line-art style (white with an ink outline, flipped in dark mode),
/// her flower clip, dot eyes, a mouth and pink cheeks.
enum PersonalTypingFace {
    static func draw(_ p: PersonalTypingClock.Pose, in gc: inout GraphicsContext, size: CGSize, dark: Bool) {
        let u = size.width
        let ink = Color(white: dark ? 0.94 : 0.12)
        let paper = Color(white: dark ? 0.22 : 0.99)
        let blush = Color(red: 1, green: 0.55, blue: 0.62).opacity(dark ? 0.55 : 0.5)
        let line = max(1.2, u * 0.05)
        let ground = size.height - line

        // A shadow that shrinks as she leaves the ground.
        let sw = u * (0.6 - p.hop * 1.2)
        gc.fill(Path(ellipseIn: CGRect(x: (u - sw) / 2, y: ground - u * 0.035, width: sw, height: u * 0.07)),
                with: .color(ink.opacity(0.12)))

        // Body box, squashed around her feet, lifted by the hop.
        let w = u * 0.8 * p.squash * p.breath
        let h = u * 0.7 / p.squash * (2 - p.breath)
        var body = gc
        body.translateBy(x: u / 2, y: ground - p.hop * u)
        body.rotate(by: .radians(p.lean))
        let box = CGRect(x: -w / 2, y: -h, width: w, height: h)
        let mochi = Path(roundedRect: box, cornerSize: CGSize(width: w * 0.48, height: h * 0.55), style: .continuous)
        body.fill(mochi, with: .color(paper))
        body.stroke(mochi, with: .color(ink), lineWidth: line)

        // Face, centred a little low like a chibi's.
        let cy = box.minY + h * 0.56
        let eyeDX = w * 0.19, eyeR = u * 0.05
        let lx = p.lookX * u * 0.035, ly = p.lookY * u * 0.03
        for sx in [-1.0, 1.0] {
            let c = CGPoint(x: sx * eyeDX + lx, y: cy + ly)
            let open = max(0.12, 1 - p.blink)
            if open < 0.3 {
                var lid = Path()
                lid.move(to: CGPoint(x: c.x - eyeR, y: c.y))
                lid.addQuadCurve(to: CGPoint(x: c.x + eyeR, y: c.y), control: CGPoint(x: c.x, y: c.y + eyeR * 0.8))
                body.stroke(lid, with: .color(ink), style: StrokeStyle(lineWidth: line * 0.8, lineCap: .round))
            } else {
                body.fill(Path(ellipseIn: CGRect(x: c.x - eyeR * 0.85, y: c.y - eyeR * 1.15 * open, width: eyeR * 1.7, height: eyeR * 2.3 * open)), with: .color(ink))
                body.fill(Path(ellipseIn: CGRect(x: c.x - eyeR * 0.15, y: c.y - eyeR * 0.85 * open, width: eyeR * 0.6, height: eyeR * 0.6)), with: .color(paper))
            }
            body.fill(Path(ellipseIn: CGRect(x: sx * w * 0.3 - u * 0.065, y: cy + u * 0.07, width: u * 0.13, height: u * 0.07))
                      , with: .color(blush))
        }
        // Mouth: a small smile, rounding to an "o" while she thinks.
        let my = cy + u * 0.11 + ly * 0.5
        if p.hmm > 0.35 {
            let r = u * 0.028 * min(1, p.hmm + 0.2)
            body.stroke(Path(ellipseIn: CGRect(x: lx * 0.5 - r, y: my - r, width: r * 2, height: r * 2.2)), with: .color(ink), lineWidth: line * 0.75)
        } else {
            var smile = Path()
            smile.move(to: CGPoint(x: lx * 0.5 - u * 0.05, y: my - u * 0.01))
            smile.addQuadCurve(to: CGPoint(x: lx * 0.5 + u * 0.05, y: my - u * 0.01), control: CGPoint(x: lx * 0.5, y: my + u * 0.045))
            body.stroke(smile, with: .color(ink), style: StrokeStyle(lineWidth: line * 0.75, lineCap: .round))
        }
        // Her flower clip, on the right like the portrait's.
        let fc = CGPoint(x: w * 0.3, y: box.minY + h * 0.14)
        let pr = u * 0.06
        for i in 0..<5 {
            let a = Double(i) / 5 * 2 * .pi - .pi / 2
            let pc = CGPoint(x: fc.x + cos(a) * pr, y: fc.y + sin(a) * pr)
            body.fill(Path(ellipseIn: CGRect(x: pc.x - pr * 0.75, y: pc.y - pr * 0.75, width: pr * 1.5, height: pr * 1.5)), with: .color(ink))
        }
        body.fill(Path(ellipseIn: CGRect(x: fc.x - pr * 0.45, y: fc.y - pr * 0.45, width: pr * 0.9, height: pr * 0.9)), with: .color(paper))
    }
}
