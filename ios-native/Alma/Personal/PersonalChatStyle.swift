// The personal conversation reads like a messenger, not a work log:
// Alma's words sit in left bubbles and the reader's in right ones, and a
// centered time marks where the day picks up again. Like a person texting,
// she shows no work and no half-written words: a typing bubble while she's
// at it, then each message whole.

import SwiftUI
import UIKit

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

/// She's thinking: her own face (the portrait's line art, in the small gray
/// disc her badge uses) while a turn is under way. Nothing hops or spins:
/// she blinks, breathes, glances about, and now and then stops, tilts her
/// head and looks off to one side to think. Livelier at first, calmer the
/// longer it runs; after a beat she mutters a word or two beside her.
struct PersonalTyping: View {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    @State private var start = Date()
    @State private var murmur: String?

    var body: some View {
        HStack(spacing: 8) {
            // Her head rises out of the disc; only her shoulders end at its rim.
            face
                .frame(width: 40, height: 40)
                .mask(PopOutAvatar())
                .background(alignment: .bottom) {
                    Circle().fill(Theme.Personal.mascotDisc).frame(width: 40, height: 40)
                }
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

    /// Only the canvas redraws per frame, from images scaled down once; the
    /// disc and the words beside it change a few times a minute at most.
    private var face: some View {
        TimelineView(.animation(minimumInterval: 1 / 30, paused: reduceMotion)) { ctx in
            let pose = reduceMotion ? PersonalTypingClock.Pose.still : PersonalTypingClock.pose(at: ctx.date.timeIntervalSince(start))
            Canvas(opaque: false, rendersAsynchronously: false) { gc, size in
                PersonalTypingFace.draw(pose, in: &gc, size: size)
            }
        }
    }

    /// A word to herself once the wait is more than a moment, then another
    /// every few seconds — never the same one twice running. Reduced motion
    /// keeps her quiet.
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

/// How her face moves `elapsed` seconds into a wait. Pure, so the pacing is
/// testable: livelier at first, easing to under half pace, with short holds
/// where she stops, tilts her head and looks off to one side, as if
/// weighing something.
enum PersonalTypingClock {
    struct Pose: Equatable {
        /// Scale around 1: a slow breath.
        var breath: Double
        /// Head tilt in radians while she stops to think.
        var lean: Double
        /// Where her eyes look, each in -1...1 (y < 0 is up).
        var lookX: Double
        var lookY: Double
        /// 0 = eyes open, 1 = shut.
        var blink: Double
        /// 0 = a faint smile, 1 = a flat, thinking mouth.
        var hmm: Double

        static let still = Pose(breath: 1, lean: 0, lookX: 0, lookY: 0, blink: 0, hmm: 0)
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
            let length = 0.6 + 0.6 * hash(k, 1.7)
            body(k, t, t + length)
            t += length + 3.5 + 2.5 * hash(k, 4.1)
            k += 1
        }
    }

    /// Wall time spent moving (holds taken out), how deep into a hold
    /// `elapsed` is (0 outside one, eased up to 1 and back), and which way
    /// that hold looks.
    static func moving(_ elapsed: Double) -> (time: Double, hold: Double, side: Double) {
        var paused = 0.0
        var hold = 0.0
        var side = 1.0
        walkHolds(until: elapsed) { k, start, end in
            if elapsed >= end {
                paused += end - start
            } else {
                paused += elapsed - start
                // Quick to look away, a beat there, then back.
                let u = (elapsed - start) / (end - start)
                hold = min(1, sin(u * .pi) * 1.6)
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
        // Breathing keeps going through holds and slows too: 2.2s → 3.6s.
        let breaths = e / 3.6 + (1 / 2.2 - 1 / 3.6) * 8 * (1 - exp(-e / 8))
        let breath = 1 + 0.012 * sin(breaths * 2 * .pi)
        // Between holds her eyes drift a little, mostly on you; in a hold
        // they go up and off to one side.
        let still = 1 - hold
        let lookX = 0.3 * sin(paced * 0.9) * sin(paced * 0.37 + 1) * still + side * 0.85 * hold
        let lookY = 0.15 * sin(paced * 0.6) * still - 0.7 * hold
        return Pose(breath: breath, lean: side * 0.07 * hold, lookX: lookX, lookY: lookY,
                    blink: blink(at: e), hmm: hold)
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

/// The disc's circle at the bottom of the frame, and everything above its
/// middle: shoulders end at the rim, her head and hair are never cut.
struct PopOutAvatar: Shape {
    func path(in rect: CGRect) -> Path {
        let d = rect.width
        let disc = CGRect(x: rect.midX - d / 2, y: rect.maxY - d, width: d, height: d)
        var p = Path(ellipseIn: disc)
        p.addRect(CGRect(x: rect.minX, y: rect.minY, width: rect.width, height: disc.midY - rect.minY))
        return p
    }
}

/// Her face for the typing disc, from the portrait's own layers (Mascot/:
/// the line art without eyes, and per eye a white, an iris and a lid, placed
/// by rig.json), composed the way the portrait page does it. Every layer is
/// scaled down once; a frame only places a handful of small images.
enum PersonalTypingFace {
    /// In the art's 1254-px space: her whole head and hair, down to the
    /// shoulders, which the disc's rim cuts off.
    static let crop = CGRect(x: 124, y: 50, width: 1000, height: 1000)

    private struct Eye {
        let frame: CGRect
        let iris: CGPoint
        let irisSize: CGSize
        let white: Image
        let irisImage: Image
        let lid: Image
    }

    private struct Layers {
        let base: Image
        let eyes: [Eye]
    }

    /// nil if the art isn't in the bundle (then the disc stays plain).
    private static let layers: Layers? = load()

    private static func load() -> Layers? {
        guard let dir = Bundle.main.url(forResource: "Mascot", withExtension: nil),
              let full = UIImage(contentsOfFile: dir.appendingPathComponent("base.png").path)
        else { return nil }
        // Enough pixels for a 36pt disc at 3x, with a little to spare.
        let k = 150 / crop.width
        func shrink(_ img: UIImage, _ rect: CGRect) -> Image {
            let fmt = UIGraphicsImageRendererFormat()
            fmt.scale = 1
            let out = CGSize(width: ceil(rect.width * k), height: ceil(rect.height * k))
            let small = UIGraphicsImageRenderer(size: out, format: fmt).image { _ in
                img.draw(in: CGRect(x: -rect.minX * k, y: -rect.minY * k,
                                    width: img.size.width * img.scale * k, height: img.size.height * img.scale * k))
            }
            return Image(uiImage: small)
        }
        // rig.json, as the portrait page reads it.
        let rig: [(String, CGRect, CGPoint, CGSize)] = [
            ("L", CGRect(x: 376, y: 524, width: 186, height: 179), CGPoint(x: 491, y: 622), CGSize(width: 50, height: 56)),
            ("R", CGRect(x: 678, y: 522, width: 171, height: 181), CGPoint(x: 748, y: 622), CGSize(width: 50, height: 56)),
        ]
        var eyes: [Eye] = []
        for (side, frame, iris, size) in rig {
            func layer(_ name: String) -> Image? {
                guard let img = UIImage(contentsOfFile: dir.appendingPathComponent("eye-\(side)-\(name).png").path) else { return nil }
                return shrink(img, CGRect(origin: .zero, size: frame.size))
            }
            guard let white = layer("white"), let irisImage = layer("iris"), let lid = layer("lid") else { return nil }
            eyes.append(Eye(frame: frame, iris: iris, irisSize: size, white: white, irisImage: irisImage, lid: lid))
        }
        return Layers(base: shrink(full, crop), eyes: eyes)
    }

    static func draw(_ p: PersonalTypingClock.Pose, in gc: inout GraphicsContext, size: CGSize) {
        guard let layers else { return }
        let ink = GraphicsContext.Shading.color(.black)
        // Work in the art's pixel space; breathe and tilt around her chin.
        let pivot = CGPoint(x: 624, y: 900)
        gc.scaleBy(x: size.width / crop.width, y: size.height / crop.height)
        gc.translateBy(x: -crop.minX, y: -crop.minY)
        gc.translateBy(x: pivot.x, y: pivot.y)
        gc.rotate(by: .radians(p.lean))
        gc.scaleBy(x: p.breath, y: p.breath)
        gc.translateBy(x: -pivot.x, y: -pivot.y)

        gc.draw(layers.base, in: crop)

        let open = max(0, 1 - p.blink)
        for eye in layers.eyes {
            // Lids meet low, like a real blink.
            let lidY = eye.iris.y + eye.irisSize.height * 0.42
            if open > 0.18 {
                var e = gc
                e.translateBy(x: 0, y: lidY)
                e.scaleBy(x: 1, y: open)
                e.translateBy(x: 0, y: -lidY)
                e.drawLayer { l in
                    l.draw(eye.white, in: eye.frame)
                    l.blendMode = .sourceAtop
                    l.draw(eye.irisImage, in: eye.frame.offsetBy(dx: p.lookX * 9, dy: p.lookY * 6))
                    l.blendMode = .normal
                    l.draw(eye.lid, in: eye.frame)
                }
            }
            if open < 0.45 {
                // Shut: one ink stroke, ∪.
                var c = gc
                c.opacity = min(1, (1 - max(0, (open - 0.18) / 0.27)) * 1.2)
                let l = eye.iris.x - eye.irisSize.width - 26, r = eye.iris.x + eye.irisSize.width + 22, y = lidY - 4
                var shut = Path()
                shut.move(to: CGPoint(x: l, y: y - 3))
                shut.addQuadCurve(to: CGPoint(x: r, y: y - 3), control: CGPoint(x: eye.iris.x, y: y + 16))
                c.stroke(shut, with: ink, style: StrokeStyle(lineWidth: 11, lineCap: .round))
            }
        }

        // Her mouth: a faint smile, flattening while she thinks.
        let mx = 624.0, my = 778.0, hw = 17.0
        let smile = 0.6 * (1 - p.hmm)
        var mouth = Path()
        mouth.move(to: CGPoint(x: mx - hw, y: my - smile * 3))
        mouth.addQuadCurve(to: CGPoint(x: mx + hw, y: my - smile * 3), control: CGPoint(x: mx, y: my + smile * 9))
        gc.stroke(mouth, with: ink, style: StrokeStyle(lineWidth: 7, lineCap: .round))
    }
}
