// The personal conversation reads like a messenger, not a work log:
// Alma's words sit in left bubbles and the reader's in right ones, a
// centered time marks where the day picks up again, and the work behind
// a reply (thinking, tool calls) folds into one quiet line that opens on
// tap. While she is still working, that line is a live pill with a clock.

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
        for m in messages where m.role != .system && !m.metadata.isCompactionSummary {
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

/// The work behind a reply, folded into one line: what she did, how many
/// steps. While a step is still running it is a pill with a spinner and the
/// time since the turn began; tapped, the full thinking and tool rows open.
struct PersonalWorkRow<Detail: View>: View {
    let parts: [Part]
    let running: Bool
    let since: Date
    @ViewBuilder let detail: () -> Detail
    @State private var expanded = DevFlags.expandAll

    private var tools: [Part] { parts.filter { $0.kind == .tool } }

    private var current: String {
        if let p = tools.last(where: { $0.state?.hasPrefix("input") == true }) ?? tools.last {
            return Self.phrase(ToolRowLabel.from(p))
        }
        return String(localized: "Thinking")
    }

    private var summary: String {
        guard let first = tools.first else { return String(localized: "Thought it over") }
        let head = Self.phrase(ToolRowLabel.from(first))
        let more = tools.count - 1
        return more > 0 ? String(localized: "\(head) and \(more) more") : head
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Button {
                Haptics.selection()
                withAnimation(Motion.snappy) { expanded.toggle() }
            } label: {
                HStack(spacing: 7) {
                    if running {
                        ProgressView().controlSize(.mini)
                        TimelineView(.periodic(from: since, by: 1)) { ctx in
                            Text("\(current) · \(Self.clock(ctx.date.timeIntervalSince(since)))")
                                .monospacedDigit()
                        }
                    } else {
                        Text(summary)
                        Image(systemName: "chevron.right")
                            .font(.caption2.weight(.semibold))
                            .rotationEffect(.degrees(expanded ? 90 : 0))
                    }
                }
                .font(.subheadline)
                .foregroundStyle(Theme.Personal.muted)
                .lineLimit(1)
                .padding(.horizontal, 12)
                .frame(height: 32)
                .personalGlass(Capsule(), .light, shadow: false)
                .contentShape(Capsule())
            }
            .buttonStyle(.pressable)
            .padding(.trailing, 40)
            if expanded {
                detail().transition(.opacity)
            }
        }
    }

    /// "Check calendar", not "Ran Check calendar": a described command
    /// reads as its description; a raw command or path only as its verb.
    static func phrase(_ l: ToolRowLabel) -> String {
        if l.object.isEmpty || l.mono { return l.verb }
        return l.verb == "Ran" ? l.object : "\(l.verb) \(l.object)"
    }

    static func clock(_ s: TimeInterval) -> String {
        let t = max(0, Int(s))
        return t >= 3600 ? String(format: "%d:%02d:%02d", t / 3600, t / 60 % 60, t % 60) : String(format: "%d:%02d", t / 60, t % 60)
    }
}
