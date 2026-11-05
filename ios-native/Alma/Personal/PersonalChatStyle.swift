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

/// She's thinking: her orb in a small bubble while a turn is under way.
/// Not a loader's even loop — it starts brisk, settles into a slower pace
/// the longer she's at it, now and then stops to turn something over, and
/// after a beat she mutters a word or two beside the bubble.
struct PersonalTyping: View {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.colorScheme) private var colorScheme

    @State private var start = Date()
    @State private var murmur: String?

    var body: some View {
        HStack(spacing: 8) {
            orb
                .frame(width: 22, height: 22)
                .padding(.horizontal, 12)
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
    private var orb: some View {
        TimelineView(.animation(minimumInterval: 1 / 30, paused: reduceMotion)) { ctx in
            let pose = reduceMotion ? PersonalTypingClock.Pose.still : PersonalTypingClock.pose(at: ctx.date.timeIntervalSince(start))
            Canvas(opaque: false, rendersAsynchronously: false) { gc, size in
                let scale = size.width / OrbSolving.canvas
                gc.translateBy(x: size.width / 2, y: size.height / 2)
                gc.rotate(by: .radians(pose.lean))
                gc.scaleBy(x: scale * pose.breath, y: scale * pose.breath)
                gc.translateBy(x: -OrbSolving.canvas / 2, y: -OrbSolving.canvas / 2)
                for dot in OrbSolving.frame(at: pose.orbTime) {
                    let grey = colorScheme == .dark ? 1 - dot.ink : dot.ink
                    let rect = CGRect(x: dot.x - dot.r, y: dot.y - dot.r, width: dot.r * 2, height: dot.r * 2)
                    gc.fill(Path(ellipseIn: rect), with: .color(Color(white: grey)))
                }
            }
            .opacity(0.85)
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
        /// Time fed to `OrbSolving.frame` (already in the orb's tempo).
        var orbTime: Double
        /// Scale around 1: a slow breath.
        var breath: Double
        /// Tilt in radians while she holds still.
        var lean: Double

        static let still = Pose(orbTime: 0.6, breath: 1, lean: 0)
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
        let breath = 1 + 0.05 * sin(breaths * 2 * .pi)
        return Pose(orbTime: 0.6 + paced * OrbSolving.speed, breath: breath, lean: side * 0.12 * hold)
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
