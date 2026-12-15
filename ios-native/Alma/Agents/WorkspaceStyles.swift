import SwiftUI

/// How the Agents home shows its workspaces above the list: the chips it
/// always had, a two-column grid of cards, or a deck of one card at a time.
/// The same choice exists on desktop and Android ("agents.workspaceStyle").
enum WorkspaceStyle: String, CaseIterable, Identifiable {
    case chips, cards, deck

    var id: String { rawValue }

    var title: String {
        switch self {
        case .chips: String(localized: "Chips")
        case .cards: String(localized: "Cards")
        case .deck: String(localized: "Deck")
        }
    }

    var icon: String {
        switch self {
        case .chips: "capsule"
        case .cards: "square.grid.2x2"
        case .deck: "rectangle.stack"
        }
    }
}

/// What a card shows of a workspace, or of All (`ws == nil`).
struct WorkspaceFace: Identifiable, Equatable {
    var id: String
    var label: String
    var machine: String? = nil
    var ws: HerdrWorkspace?
    var tabs: Int
    var working: Int
    var waiting: Bool
    var muted: Bool
    var pinned: Bool = false
    /// The project's own logo, shown in place of the letter.
    var icon: UIImage? = nil

    /// The serif letter on the card.
    var mono: String {
        guard let first = label.first else { return "" }
        return String(first).uppercased()
    }

    var tabsText: String {
        tabs == 1 ? String(localized: "1 tab") : String(localized: "\(tabs) tabs")
    }

    /// All, then each workspace in the bar's order (pinned first).
    static func all(
        _ snapshot: HerdrSnapshot,
        muted: Set<String>,
        sort: AgentSort,
        pinned: [String] = [],
        icons: [String: UIImage] = [:],
        machine: (HerdrWorkspace) -> String? = { $0.machine }
    ) -> [WorkspaceFace] {
        let agents = snapshot.panes.filter { $0.agent != nil }
        let pinnedSet = Set(pinned)
        var faces = [WorkspaceFace(
            id: "", label: String(localized: "All"), ws: nil, tabs: snapshot.tabs.count,
            working: agents.filter { $0.agentStatus == .working }.count,
            waiting: agents.contains { $0.agentStatus == .blocked }, muted: false
        )]
        for ws in snapshot.workspaces(sortedBy: sort, pinned: pinned) {
            let ids = Set(ws.ids)
            let mine = agents.filter { ids.contains($0.workspaceID) }
            faces.append(WorkspaceFace(
                id: ws.id, label: ws.label, machine: machine(ws), ws: ws,
                tabs: snapshot.tabs.filter { ids.contains($0.workspaceID) }.count,
                working: mine.filter { $0.agentStatus == .working }.count,
                waiting: mine.contains { $0.agentStatus == .blocked },
                muted: ws.ids.contains(where: muted.contains),
                pinned: ws.ids.contains(where: pinnedSet.contains),
                icon: ws.ids.lazy.compactMap { icons[$0] }.first
            ))
        }
        return faces
    }
}

/// The cards' shared ink: flat and monochrome in both themes; only an agent
/// waiting on you is in colour.
private enum Ink {
    /// A card at rest and the chosen one lifted off it: --pill and --card in
    /// light; dark raises by lightening, so --card and --pill-hover there.
    static let rest = Theme.dyn(0xf1f1f4, 0x232327)
    static let lifted = Theme.dyn(0xffffff, 0x36363d)
    /// The step between them (--pill-hover; --pill in dark): the deck's
    /// middle card.
    static let between = Theme.dyn(0xe9e9ee, 0x2d2d33)
    static let hairline: CGFloat = 0.75
    static let waiting = AgentStatus.blocked.color
    /// Strong ease-out (UI motion rule), for the deck's card coming in.
    static let swap = Animation.timingCurve(0.23, 1, 0.32, 1, duration: 0.22)
}

/// Which workspace cards show, in what order. Folded, six: the first six,
/// the chosen one taking the sixth place when it isn't among them. Open,
/// all: the `head` (the cards showing when the grid opened) first, where
/// they were, then the rest in the bar's order, so opening never moves a
/// card already showing. Android: `spaceCardOrder`.
enum WorkspaceCardOrder {
    static let limit = 6

    static func shown(_ faces: [WorkspaceFace], head: [String], selected: String, expanded: Bool) -> [WorkspaceFace] {
        guard faces.count > limit else { return faces }
        let first = head.compactMap { id in faces.first { $0.id == id } }
        let ids = Set(first.map(\.id))
        let order = first + faces.filter { !ids.contains($0.id) }
        if expanded { return order }
        var list = Array(order.prefix(limit))
        if !list.contains(where: { $0.id == selected }), let chosen = order.first(where: { $0.id == selected }) {
            list[limit - 1] = chosen
        }
        return list
    }
}

/// Two columns of cards, as the sidebar shows the open page: --pill until
/// chosen, then --card on a hairline. A letter, the name, its tabs and how
/// many agents work there. Six show until asked for the rest; the chosen
/// one is always among them.
struct WorkspaceCards<Menu: View>: View {
    let faces: [WorkspaceFace]
    @Binding var selected: String
    var inset: CGFloat = Theme.Spacing.gutter
    @ViewBuilder var menu: (HerdrWorkspace) -> Menu
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var expanded = false
    /// The cards showing when "N More" was tapped. They keep their places
    /// and the rest come in after them: a chosen card lifted into the sixth
    /// place went back to its own when the grid opened, and every card
    /// after it shuffled along.
    @State private var head: [String] = []
    /// The cards "N More" brought have faded in.
    @State private var revealed = true

    private static var limit: Int { WorkspaceCardOrder.limit }

    private var folded: [WorkspaceFace] {
        WorkspaceCardOrder.shown(faces, head: head, selected: selected, expanded: false)
    }

    private var shown: [WorkspaceFace] {
        WorkspaceCardOrder.shown(faces, head: head, selected: selected, expanded: expanded)
    }

    var body: some View {
        let shown = shown
        VStack(spacing: 6) {
            ForEach(Array(stride(from: 0, to: shown.count, by: 2)), id: \.self) { i in
                HStack(spacing: 6) {
                    tile(shown[i], fresh: i >= Self.limit)
                    if i + 1 < shown.count {
                        tile(shown[i + 1], fresh: i + 1 >= Self.limit)
                    } else {
                        Color.clear.frame(maxWidth: .infinity)
                    }
                }
            }
            if faces.count > Self.limit {
                Button {
                    Haptics.selection()
                    toggle()
                } label: {
                    Text(expanded ? String(localized: "Show Less") : String(localized: "\(faces.count - Self.limit) More"))
                        .font(.footnote)
                        .foregroundStyle(Theme.Text.secondary)
                        .frame(maxWidth: .infinity)
                        .padding(.vertical, 4)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
        }
        .padding(.horizontal, inset)
        .padding(.vertical, 2)
        .onChange(of: faces.filter(\.pinned).map(\.id)) { _, _ in
            head = []
        }
        #if DEBUG
        // ALMA_DEV_HERDR_CARDS_TOGGLE=1: "N More" is tapped every 2.5s, for
        // filming what the shown cards do (they must hold still).
        .task {
            guard ProcessInfo.processInfo.environment["ALMA_DEV_HERDR_CARDS_TOGGLE"] == "1" else { return }
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(2.5))
                toggle()
            }
        }
        #endif
    }

    /// Opens or closes the grid in one step. The grid sits in the list's
    /// header, and a header the list resizes under an animation is drawn
    /// twice, cross-faded, with the copy that grows starting half the
    /// growth lower: every card already showing dropped and slid back up.
    /// So the header takes its new height at once, and only the cards that
    /// were not there fade in.
    private func toggle() {
        let opening = !expanded
        if opening { head = folded.map(\.id) }
        var still = Transaction()
        still.disablesAnimations = true
        withTransaction(still) {
            expanded = opening
            revealed = !opening
        }
        if opening {
            DispatchQueue.main.async {
                withAnimation(.timingCurve(0.23, 1, 0.32, 1, duration: 0.22)) { revealed = true }
            }
        }
    }

    private func tile(_ f: WorkspaceFace, fresh: Bool) -> some View {
        let on = selected == f.id
        let hidden = fresh && !revealed
        return Button {
            Haptics.selection()
            withAnimation(Motion.snappy) { selected = f.id }
        } label: {
            HStack(spacing: 9) {
                // The letter's tile swaps with the card: --card on the
                // pill, --pill on the chosen card.
                if let icon = f.icon {
                    // The project's own logo goes without the tile.
                    Image(uiImage: icon)
                        .resizable()
                        .interpolation(.high)
                        .scaledToFit()
                        .frame(width: 24, height: 24)
                        .clipShape(RoundedRectangle(cornerRadius: 5.5, style: .continuous))
                } else {
                    RoundedRectangle(cornerRadius: 6, style: .continuous)
                        .fill(on ? Ink.rest : Ink.lifted)
                        .frame(width: 24, height: 24)
                        .overlay {
                            if f.ws == nil {
                                Image(systemName: "square.stack").font(.system(size: 11, weight: .medium))
                            } else {
                                Text(f.mono).font(.system(size: 12, weight: .semibold))
                            }
                        }
                        .foregroundStyle(on ? Theme.Text.primary : Theme.Palette.control)
                }
                VStack(alignment: .leading, spacing: 1) {
                    HStack(spacing: 4) {
                        Text(f.label)
                            .font(.system(size: 13, weight: .medium))
                            .foregroundStyle(on ? Theme.Text.primary : Theme.Text.primary.opacity(0.8))
                            .lineLimit(1)
                            .truncationMode(.tail)
                        if f.pinned {
                            Image(systemName: "pin.fill").font(.system(size: 9)).foregroundStyle(Theme.Text.tertiary)
                        }
                        if f.muted {
                            Image(systemName: "bell.slash").font(.system(size: 9)).foregroundStyle(Theme.Text.tertiary)
                        }
                    }
                    HStack(spacing: 4) {
                        Text(f.machine.map { "\($0) · \(f.tabsText)" } ?? f.tabsText)
                            .truncationMode(.tail)
                        if f.working > 0 {
                            AgentWorkingIndicator(size: 10)
                            Text("\(f.working)").monospacedDigit()
                        }
                    }
                    .font(.system(size: 11))
                    .foregroundStyle(Theme.Text.tertiary)
                    .lineLimit(1)
                }
                Spacer(minLength: 0)
            }
            .padding(.leading, 9)
            .padding(.trailing, 10)
            .padding(.vertical, 9)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(RoundedRectangle(cornerRadius: 10, style: .continuous).fill(on ? Ink.lifted : Ink.rest))
            .overlay {
                if on {
                    RoundedRectangle(cornerRadius: 10, style: .continuous).strokeBorder(Theme.Palette.border, lineWidth: Ink.hairline)
                }
            }
            .overlay(alignment: .topTrailing) {
                if f.waiting {
                    Circle().fill(Ink.waiting).frame(width: 5, height: 5).padding(9)
                }
            }
            .contentShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
            .animation(.easeOut(duration: 0.18), value: on)
        }
        .buttonStyle(PressableStyle(scale: 0.97, dim: 1))
        .contextMenu { if let ws = f.ws { menu(ws) } }
        .accessibilityAddTraits(on ? .isSelected : [])
        .opacity(hidden ? 0 : 1)
        .scaleEffect(hidden && !reduceMotion ? 0.96 : 1)
    }
}

/// One workspace at a time, lifted like the chosen card, the others stacked
/// behind it as two borderless edges sinking back a step at a time; a row of
/// pips below says where in the deck it is. Swipe or tap
/// the card for the next, tap a pip to jump.
struct WorkspaceDeck<Menu: View>: View {
    let faces: [WorkspaceFace]
    @Binding var selected: String
    var inset: CGFloat = Theme.Spacing.gutter
    @ViewBuilder var menu: (HerdrWorkspace) -> Menu
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private static var cardHeight: CGFloat { 80 }

    private var index: Int { faces.firstIndex { $0.id == selected } ?? 0 }

    var body: some View {
        VStack(spacing: 10) {
            ZStack(alignment: .top) {
                if faces.count > 2 { edge(inset: 16, offset: 10, fill: Ink.rest) }
                if faces.count > 1 { edge(inset: 8, offset: 5, fill: Ink.between) }
                if faces.indices.contains(index) {
                    card(faces[index], at: index)
                        .id(faces[index].id)
                        .transition(.asymmetric(
                            insertion: reduceMotion ? .opacity : .opacity.combined(with: .offset(y: 4)),
                            removal: .opacity
                        ))
                }
            }
            .frame(height: Self.cardHeight + 10, alignment: .top)
            pips
        }
        .padding(.horizontal, inset)
        .padding(.vertical, 2)
    }

    private func edge(inset: CGFloat, offset: CGFloat, fill: Color) -> some View {
        RoundedRectangle(cornerRadius: 10, style: .continuous)
            .fill(fill)
            .frame(height: Self.cardHeight)
            .padding(.horizontal, inset)
            .offset(y: offset)
    }

    private func card(_ f: WorkspaceFace, at i: Int) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(alignment: .firstTextBaseline) {
                HStack(spacing: 6) {
                    Text(f.ws == nil ? String(localized: "All Workspaces") : f.label)
                        .font(.system(size: 17, weight: .semibold))
                        .foregroundStyle(Theme.Text.primary)
                        .lineLimit(1)
                        .truncationMode(.tail)
                    if f.pinned {
                        Image(systemName: "pin.fill").font(.system(size: 10)).foregroundStyle(Theme.Text.tertiary)
                    }
                }
                Spacer(minLength: 8)
                Text(String(format: "%02d / %02d", i, max(faces.count - 1, 0)))
                    .font(.system(size: 11))
                    .foregroundStyle(Theme.Palette.control)
                    .monospacedDigit()
            }
            Spacer(minLength: 0)
            HStack(spacing: 12) {
                if let m = f.machine, !m.isEmpty {
                    Text(m).lineLimit(1).truncationMode(.tail)
                }
                Text(f.tabsText)
                if f.working > 0 {
                    HStack(spacing: 5) {
                        AgentWorkingIndicator(size: 10)
                        Text(String(localized: "\(f.working) working"))
                    }
                }
                if f.waiting {
                    HStack(spacing: 5) {
                        Circle().fill(Ink.waiting).frame(width: 5, height: 5)
                        Text(String(localized: "needs you"))
                    }
                }
                if f.muted {
                    Image(systemName: "bell.slash").font(.system(size: 10)).foregroundStyle(Theme.Text.tertiary)
                }
            }
            .font(.system(size: 11.5))
            .foregroundStyle(Theme.Text.secondary)
            .lineLimit(1)
        }
        .padding(.horizontal, 14)
        .padding(.top, 12)
        .padding(.bottom, 11)
        .frame(maxWidth: .infinity, alignment: .leading)
        .frame(height: Self.cardHeight)
        .background(RoundedRectangle(cornerRadius: 10, style: .continuous).fill(Ink.lifted))
        .overlay(RoundedRectangle(cornerRadius: 10, style: .continuous).strokeBorder(Theme.Palette.border, lineWidth: Ink.hairline))
        .contentShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
        .onTapGesture { step(1) }
        .simultaneousGesture(
            DragGesture(minimumDistance: 20).onEnded { g in
                let dx = g.translation.width
                guard abs(dx) > 30, abs(dx) > abs(g.translation.height) else { return }
                step(dx < 0 ? 1 : -1)
            }
        )
        .contextMenu { if let ws = f.ws { menu(ws) } }
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isButton)
        .accessibilityAdjustableAction { direction in
            switch direction {
            case .increment: step(1)
            case .decrement: step(-1)
            @unknown default: break
            }
        }
    }

    private var pips: some View {
        HStack(spacing: 0) {
            ForEach(faces) { f in
                let on = f.id == selected
                Capsule()
                    .fill(on ? Theme.Text.primary.opacity(0.6) : f.waiting ? Ink.waiting : Theme.Text.primary.opacity(0.16))
                    .frame(width: on ? 12 : 4, height: 4)
                    .padding(.horizontal, 3)
                    .frame(height: 16)
                    .contentShape(Rectangle())
                    .onTapGesture { go(to: f.id) }
                    .accessibilityHidden(true)
            }
        }
        .frame(maxWidth: .infinity)
        .animation(.timingCurve(0.77, 0, 0.175, 1, duration: 0.2), value: selected)
    }

    private func step(_ d: Int) {
        guard faces.count > 1 else { return }
        let n = faces.count
        go(to: faces[((index + d) % n + n) % n].id)
    }

    private func go(to id: String) {
        guard id != selected else { return }
        Haptics.selection()
        withAnimation(reduceMotion ? .easeOut(duration: 0.15) : Ink.swap) { selected = id }
    }
}
