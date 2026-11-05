// When Alma hands coding work to a herdr chat, the reply ends with it: a
// card with the chat, its workspace and how it is doing, live. Tapped, the
// chat opens. Found in the turn's own tool output (`alma herdr new|send`
// prints `Herdr chat <started|continued>: <pane> [<agent>] in "<workspace>"`).

import SwiftUI

struct HerdrChatMade: Equatable, Identifiable {
    let paneID: String
    let agent: String
    let workspace: String
    let reused: Bool

    var id: String { paneID }

    /// Every chat the turn handed work to, in order, each once.
    static func find(in parts: [Part]) -> [HerdrChatMade] {
        var out: [HerdrChatMade] = []
        for p in parts where p.kind == .tool {
            for made in parse(text(p.output)) where !out.contains(where: { $0.paneID == made.paneID }) {
                out.append(made)
            }
        }
        return out
    }

    /// The line is printed first and last (so a `| tail` keeps it); anything
    /// may lead it (`✅ `) and colour codes are dropped first. Each chat once.
    static func parse(_ s: String) -> [HerdrChatMade] {
        var out: [HerdrChatMade] = []
        let plain = s.replacing(/\u{1B}\[[0-9;?]*[ -\/]*[@-~]/, with: "")
        for m in plain.matches(of: /Herdr chat (started|continued): (\S+) \[([a-z]+)\] in "([^"\n]*)"/)
        where !out.contains(where: { $0.paneID == String(m.2) }) {
            out.append(HerdrChatMade(paneID: String(m.2), agent: String(m.3), workspace: String(m.4), reused: m.1 == "continued"))
        }
        return out
    }

    /// A tool part's output as plain text (also read for dispatched runs).
    static func text(_ v: JSONValue) -> String {
        switch v {
        case .string(let s): return s
        case .array(let a): return a.map(text).joined(separator: "\n")
        case .object(let o): return o.values.map(text).joined(separator: "\n")
        default: return ""
        }
    }
}

struct PersonalHerdrCard: View {
    @Environment(AppModel.self) private var app
    let made: HerdrChatMade

    private var pane: HerdrPane? { app.agents?.snapshot.pane(made.paneID) }
    /// herdr is answering and the chat isn't in it: its tab was closed.
    private var gone: Bool {
        guard let agents = app.agents, agents.connected, agents.herdrOnline else { return false }
        return pane == nil && !agents.snapshot.panes.isEmpty
    }

    var body: some View {
        let kind = AgentKind(rawValue: pane?.agent ?? made.agent)
        let status = pane?.agentStatus ?? .unknown
        Button {
            guard !gone else { return }
            Haptics.impact(.light)
            app.open(threadId: AgentRoute.pane(made.paneID), push: true)
        } label: {
            VStack(alignment: .leading, spacing: 0) {
                HStack(spacing: 6) {
                    SwiftUI.Group {
                        if let kind {
                            Image(kind.image).renderingMode(.template).resizable().scaledToFit().frame(width: 11, height: 11)
                        } else {
                            Image(systemName: "terminal").font(.system(size: 10, weight: .bold))
                        }
                    }
                    // The ink disc flips to near-white in dark mode, so the mark
                    // takes the paired on-primary ink, not a fixed white.
                    .foregroundStyle(Theme.Personal.onPrimary)
                    .frame(width: 20, height: 20)
                    .background(Theme.Personal.primary, in: Circle())
                    Text(gone ? "Herdr · Closed" : made.reused ? "Herdr · Continued" : "Herdr · New chat")
                        .font(.system(size: 13))
                        .foregroundStyle(Theme.Personal.muted)
                    Spacer(minLength: 0)
                    if !gone {
                        Image(systemName: "chevron.right")
                            .font(.system(size: 12, weight: .semibold))
                            .foregroundStyle(Theme.Personal.muted)
                    }
                }
                Text(headline)
                    .font(.system(size: 16.5, weight: .semibold))
                    .foregroundStyle(Theme.Personal.ink)
                    .multilineTextAlignment(.leading)
                    .lineLimit(3)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(.top, 7)
                    .padding(.bottom, 11)
                HStack(alignment: .top, spacing: 8) {
                    tile("Workspace", made.workspace, detail: pane?.shortCwd)
                    tile("Status", gone ? String(localized: "Closed") : String(localized: String.LocalizationValue(status.label)), dot: gone ? nil : status)
                }
                // The tiles fill the row's height to match each other; the
                // row takes only the taller one's. Without this the chat's
                // hold (the newest exchange is offered the reading area)
                // stretched the card most of a screen tall, blank below.
                .fixedSize(horizontal: false, vertical: true)
            }
            .padding(13)
            .frame(maxWidth: .infinity, alignment: .leading)
            .personalGlass(RoundedRectangle(cornerRadius: 20, style: .continuous), .regular, shadow: false)
            .contentShape(RoundedRectangle(cornerRadius: 20, style: .continuous))
            .opacity(gone ? 0.6 : 1)
        }
        .buttonStyle(.pressable)
        .disabled(gone)
        .padding(.trailing, 40)
        .accessibilityElement(children: .combine)
        .accessibilityHint(gone ? "" : "Opens the chat in herdr")
    }

    /// What the chat is on: its latest turn once named, else its title,
    /// else which agent it is.
    private var headline: String {
        if let t = pane?.turnTitle, !t.isEmpty { return t }
        if let t = pane?.title, !t.isEmpty { return t }
        return String(localized: "\(AgentKind(rawValue: made.agent)?.title ?? made.agent) is on it")
    }

    private func tile(_ key: LocalizedStringKey, _ value: String, detail: String? = nil, dot: AgentStatus? = nil) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(key)
                .font(.system(size: 12))
                .foregroundStyle(Theme.Personal.muted)
            HStack(spacing: 5) {
                if let dot, dot != .idle, dot != .unknown {
                    Circle().fill(dot.color).frame(width: 7, height: 7)
                }
                Text(value)
                    .font(.system(size: 15, weight: .semibold))
                    .foregroundStyle(Theme.Personal.ink)
                    .lineLimit(1)
            }
            if let detail {
                Text(detail)
                    .font(.system(size: 12))
                    .foregroundStyle(Theme.Personal.muted)
                    .lineLimit(1)
                    .truncationMode(.middle)
            }
        }
        .padding(.horizontal, 11)
        .padding(.vertical, 8)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .personalChip(RoundedRectangle(cornerRadius: 12, style: .continuous))
    }
}
