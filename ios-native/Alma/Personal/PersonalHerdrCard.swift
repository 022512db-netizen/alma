// When Alma hands coding work to a herdr chat, the reply ends with it: a
// card with the chat, its workspace and how it is doing, live. Tapped, the
// chat opens. Found in the turn's own tool output (`alma herdr new|send`
// prints `Herdr chat <started|continued>: <pane> [<agent>] in "<workspace>"`;
// `alma herdr card` the same with no verb, for a chat it only shows, busy or not).

import SwiftUI

struct HerdrChatMade: Equatable, Identifiable {
    let paneID: String
    let agent: String
    let workspace: String
    let reused: Bool
    /// Only shown (`alma herdr card`): nothing was sent to it.
    var shown = false

    var id: String { paneID }

    /// Every chat the turn handed work to, in order, each once.
    static func find(in parts: [Part]) -> [HerdrChatMade] {
        var out: [HerdrChatMade] = []
        // A reply's row asks on every body pass, a long work log has dozens
        // of tool outputs, and the regex (after dropping colour codes) went
        // through each in full: most of a scrolled chat's main thread. The
        // line is plain text (task.ts), so outputs without it are passed by.
        for p in parts where p.kind == .tool && mentions(p.output) {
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
        for m in plain.matches(of: /Herdr chat(?: (started|continued))?: (\S+) \[([a-z]+)\] in "([^"\n]*)"/)
        where !out.contains(where: { $0.paneID == String(m.2) }) {
            out.append(HerdrChatMade(paneID: String(m.2), agent: String(m.3), workspace: String(m.4), reused: m.1 != "started", shown: m.1 == nil))
        }
        return out
    }

    /// The folder the chat works in, by name, when the workspace's own name
    /// doesn't already say it. The name is what tells a project apart; the
    /// path above it (`~/workspace/projects/`) is the same on every card.
    static func folder(cwd: String?, workspace: String) -> String? {
        guard var cwd, !cwd.isEmpty else { return nil }
        while cwd.count > 1, cwd.hasSuffix("/") { cwd.removeLast() }
        let home = cwd == "~" || cwd.wholeMatch(of: /\/(Users|home)\/[^\/]+/) != nil
        let name = cwd == "/" ? "/" : home ? "~" : (cwd as NSString).lastPathComponent
        return name.caseInsensitiveCompare(workspace) == .orderedSame ? nil : name
    }

    /// Whether some string in v says "Herdr chat", without joining them.
    static func mentions(_ v: JSONValue) -> Bool {
        switch v {
        case .string(let s): return s.contains("Herdr chat")
        case .array(let a): return a.contains(where: mentions)
        case .object(let o): return o.values.contains(where: mentions)
        default: return false
        }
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
    @AppEnvironment private var app
    let made: HerdrChatMade

    private var pane: HerdrPane? { app.agents?.snapshot.pane(made.paneID) }
    /// herdr is answering and the chat isn't in it: its tab was closed,
    /// even when it was herdr's last (AgentsModel.chatGone).
    private var gone: Bool { app.agents?.chatGone(made.paneID) ?? false }

    var body: some View {
        HerdrCardFace(made: made, pane: pane, gone: gone, tabName: pane.flatMap { app.agents?.snapshot.tab($0.tabID) }.flatMap { $0.isNamed ? $0.label : nil }) {
            Haptics.impact(.light)
            app.open(threadId: AgentRoute.pane(made.paneID), push: true)
        }
    }
}

/// The card itself, from what herdr says of the chat.
struct HerdrCardFace: View {
    let made: HerdrChatMade
    let pane: HerdrPane?
    let gone: Bool
    /// The name the chat's tab was given (`alma herdr new --title`), nil
    /// for a tab nobody named.
    var tabName: String? = nil
    var open: () -> Void = {}

    var body: some View {
        let kind = AgentKind(rawValue: pane?.agent ?? made.agent)
        let status = pane?.agentStatus ?? .unknown
        Button {
            guard !gone else { return }
            open()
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
                    Text(gone ? "Herdr · Closed" : made.shown ? "Herdr · Chat" : made.reused ? "Herdr · Continued" : "Herdr · New chat")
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
                    .lineLimit(2)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(.top, 7)
                    .padding(.bottom, 11)
                let workspace = tile("Workspace", made.workspace, detail: HerdrChatMade.folder(cwd: pane?.cwd, workspace: made.workspace))
                let state = tile("Status", gone ? String(localized: "Closed") : String(localized: String.LocalizationValue(status.label)), dot: gone ? nil : status)
                TileRow { workspace; state }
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

    /// What the chat is on: the name its tab was given (`alma herdr new
    /// --title`, as on the Mac), else the pane's, else its latest turn once
    /// named, else its title, else which agent it is ("… is on it" only
    /// while it works: a pane with no title of its own otherwise said so long
    /// after it had finished). A paste placeholder is never a name.
    private var headline: String {
        if let t = tabName?.trimmingCharacters(in: .whitespaces), !t.isEmpty, !HerdrPane.isPastePlaceholder(t) { return t }
        if let t = pane?.label, !t.isEmpty, !HerdrPane.isPastePlaceholder(t) { return t }
        if let t = pane?.turnTitle, !t.isEmpty { return t }
        if let t = pane?.title, !t.isEmpty { return t }
        let who = AgentKind(rawValue: made.agent)?.title ?? made.agent
        return pane == nil && !gone || pane?.agentStatus == .working ? String(localized: "\(who) is on it") : who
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
                    .lineLimit(2)
            }
            if let detail {
                Label(detail, systemImage: "folder")
                    .labelStyle(FolderLabel())
                    .lineLimit(2)
            }
        }
        .padding(.horizontal, 11)
        .padding(.vertical, 8)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .personalChip(RoundedRectangle(cornerRadius: 12, style: .continuous))
    }
}

private struct FolderLabel: LabelStyle {
    func makeBody(configuration: Configuration) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 4) {
            configuration.icon.font(.system(size: 10))
            configuration.title.font(.system(size: 12))
        }
        .foregroundStyle(Theme.Personal.muted)
    }
}

/// Two equal columns while each tile reads whole in half the row; stacked
/// when a long name would otherwise break or be cut.
private struct TileRow: Layout {
    var spacing: CGFloat = 8

    private func column(_ width: CGFloat?, _ subviews: Subviews) -> CGFloat? {
        guard let width, !subviews.isEmpty else { return nil }
        let col = (width - spacing * CGFloat(subviews.count - 1)) / CGFloat(subviews.count)
        return subviews.allSatisfy { $0.sizeThatFits(.unspecified).width <= col + 0.5 } ? col : nil
    }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let width = proposal.width ?? subviews.map { $0.sizeThatFits(.unspecified).width }.reduce(0, +) + spacing * CGFloat(max(subviews.count - 1, 0))
        if let col = column(width, subviews) {
            return CGSize(width: width, height: subviews.map { $0.sizeThatFits(ProposedViewSize(width: col, height: nil)).height }.max() ?? 0)
        }
        let heights = subviews.map { $0.sizeThatFits(ProposedViewSize(width: width, height: nil)).height }
        return CGSize(width: width, height: heights.reduce(0, +) + spacing * CGFloat(max(subviews.count - 1, 0)))
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        if let col = column(bounds.width, subviews) {
            for (i, v) in subviews.enumerated() {
                v.place(at: CGPoint(x: bounds.minX + CGFloat(i) * (col + spacing), y: bounds.minY), proposal: ProposedViewSize(width: col, height: bounds.height))
            }
            return
        }
        var y = bounds.minY
        for v in subviews {
            let h = v.sizeThatFits(ProposedViewSize(width: bounds.width, height: nil)).height
            v.place(at: CGPoint(x: bounds.minX, y: y), proposal: ProposedViewSize(width: bounds.width, height: h))
            y += h + spacing
        }
    }
}
