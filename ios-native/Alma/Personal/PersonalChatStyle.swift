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

/// She's typing: three dots in her bubble while a turn is under way.
struct PersonalTyping: View {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        TimelineView(.animation(minimumInterval: 1 / 30, paused: reduceMotion)) { ctx in
            let t = ctx.date.timeIntervalSinceReferenceDate
            HStack(spacing: 5) {
                ForEach(0..<3, id: \.self) { i in
                    // A wave across the dots, one cycle a little over a second.
                    let phase = reduceMotion ? 0.5 : (sin((t * 5.2) - Double(i) * 0.9) + 1) / 2
                    Circle()
                        .fill(Theme.Personal.muted)
                        .frame(width: 7, height: 7)
                        .opacity(0.35 + 0.55 * phase)
                        .offset(y: reduceMotion ? 0 : -2.5 * phase)
                }
            }
            .padding(.horizontal, 15)
            .frame(height: 38)
            .personalGlass(RoundedRectangle(cornerRadius: 20, style: .continuous), .regular, shadow: false)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Alma is typing")
    }
}
