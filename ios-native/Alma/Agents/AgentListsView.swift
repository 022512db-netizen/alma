// The two indexes behind the agents home: every workspace on the Mac, and
// every agent across them, sorted by what it needs from you.

import SwiftUI

/// Every workspace, with how many tabs and agents it holds and the most
/// pressing state among them. A tap opens the workspace's tabs.
struct SpacesView: View {
    @AppEnvironment private var app
    @AppStorage("agents.sortSpaces") private var spaceSort = AgentSort.herdr
    @State private var editMode = EditMode.inactive

    var body: some View {
        let snapshot = app.agents?.snapshot ?? .empty
        let spaces = snapshot.workspaces(sortedBy: spaceSort)
        List {
            ForEach(spaces) { ws in
                NavigationLink(value: AgentRoute.workspace(ws.id)) { SpaceRow(snapshot: snapshot, workspace: ws) }
            }
            // Drag to reorder, in herdr's own order only.
            .onMove(perform: spaceSort == .herdr ? { from, to in
                guard let agents = app.agents, let i = from.first else { return }
                Haptics.impact(.light)
                Task { try? await agents.move(spaces[i], to: to) }
            } : nil)
        }
        .environment(\.editMode, $editMode)
        .listStyle(.insetGrouped)
        .scrollContentBackground(.hidden)
        .background(Theme.Surface.background.ignoresSafeArea())
        .animation(Motion.snappy, value: snapshot)
        .navigationTitle("Spaces")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                if editMode.isEditing {
                    Button("Done") { withAnimation(Motion.snappy) { editMode = .inactive } }
                } else if spaces.count > 1 {
                    Button("Reorder", systemImage: "line.3.horizontal") {
                        spaceSort = .herdr
                        withAnimation(Motion.snappy) { editMode = .active }
                    }
                }
            }
        }
        .refreshable { app.agents?.kick() }
        .overlay {
            if snapshot.workspaces.isEmpty {
                ContentUnavailableView("No workspaces", systemImage: "square.stack", description: Text("Open a folder on your computer to start an agent in it."))
            }
        }
    }
}

private struct SpaceRow: View {
    @AppEnvironment private var app
    let snapshot: HerdrSnapshot
    let workspace: HerdrWorkspace

    var body: some View {
        let panes = snapshot.panes.filter { $0.workspaceID == workspace.id }
        let agents = panes.filter { $0.agent != nil }
        // The state that most needs a look: an agent waiting beats one at work.
        let top = agents.map { app.agents?.shownStatus($0) ?? $0.agentStatus }.min()
        HStack(spacing: 12) {
            ListLinkTile(systemImage: "folder")
            VStack(alignment: .leading, spacing: 2) {
                Text(workspace.label)
                    .foregroundStyle(Theme.Text.primary)
                    .lineLimit(1)
                Text(summary(tabs: snapshot.tabs(in: workspace).count, agents: agents.count, folder: panes.first?.shortCwd))
                    .font(.footnote)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
            }
            Spacer(minLength: 0)
            if let top, top != .unknown, top != .idle {
                StatusAccessory(status: top)
                    .id(top)
                    .transition(.blurReplace)
            }
        }
    }

    private func summary(tabs: Int, agents: Int, folder: String?) -> String {
        var parts = [tabs == 1 ? String(localized: "1 tab") : String(localized: "\(tabs) tabs")]
        if agents > 0 { parts.append(agents == 1 ? String(localized: "1 agent") : String(localized: "\(agents) agents")) }
        if let folder { parts.append(folder) }
        return parts.joined(separator: " · ")
    }
}

/// Every agent on the Mac, grouped by what it needs: waiting on you first,
/// then at work, finished, and idle.
struct AllAgentsView: View {
    @AppEnvironment private var app

    private static let groups: [(AgentStatus, String)] = [
        (.blocked, "Needs Input"),
        (.working, "Working"),
        (.done, "Done"),
        (.idle, "Idle"),
        (.unknown, "Other"),
    ]

    var body: some View {
        let snapshot = app.agents?.snapshot ?? .empty
        let agents = snapshot.panes.filter { $0.agent != nil }
        List {
            ForEach(Self.groups, id: \.0) { status, title in
                let members = agents.filter { $0.agentStatus == status }
                if !members.isEmpty {
                    Section(LocalizedStringKey(title)) {
                        ForEach(members) { pane in
                            NavigationLink(value: AgentRoute.pane(pane.id)) { AgentRow(snapshot: snapshot, pane: pane) }
                        }
                    }
                }
            }
        }
        .listStyle(.insetGrouped)
        .scrollContentBackground(.hidden)
        .background(Theme.Surface.background.ignoresSafeArea())
        .animation(Motion.snappy, value: snapshot)
        .navigationTitle("Agents")
        .navigationBarTitleDisplayMode(.inline)
        .refreshable { app.agents?.kick() }
        .overlay {
            if agents.isEmpty {
                ContentUnavailableView("No agents", systemImage: "sparkle", description: Text("Agents running in herdr on your computer show up here."))
            }
        }
    }
}

private struct AgentRow: View {
    @AppEnvironment private var app
    let snapshot: HerdrSnapshot
    let pane: HerdrPane

    private var status: AgentStatus { app.agents?.shownStatus(pane) ?? pane.agentStatus }

    var body: some View {
        HStack(spacing: 12) {
            VStack(alignment: .leading, spacing: 2) {
                Text(snapshot.name(of: pane))
                    .foregroundStyle(Theme.Text.primary)
                    .lineLimit(1)
                HStack(spacing: 4) {
                    AgentGlyph(agent: pane.agent)
                    Text([snapshot.workspace(pane.workspaceID)?.label, pane.shortCwd].compactMap { $0 }.joined(separator: " · "))
                        .lineLimit(1)
                }
                .font(.footnote)
                .foregroundStyle(.secondary)
            }
            Spacer(minLength: 0)
            StatusAccessory(status: status)
                .id(status)
                .transition(.blurReplace)
        }
    }
}

/// A small monochrome mark for the agent in a pane, set before a row's
/// subtitle in the subtitle's own colour: a terminal for a plain shell,
/// nothing for agents without a mark.
struct AgentGlyph: View {
    let agent: String?
    @ScaledMetric(relativeTo: .footnote) private var size: CGFloat = 11

    var body: some View {
        switch agent {
        case let name? where AgentKind(rawValue: name) != nil:
            let kind = AgentKind(rawValue: name)!
            Image(kind.image)
                .resizable()
                .scaledToFit()
                .frame(width: size, height: size)
                .accessibilityLabel(kind.title)
        case nil:
            Image(systemName: "terminal")
                .font(.system(size: size - 1, weight: .medium))
                .frame(width: size, height: size)
                .accessibilityLabel("Terminal")
        default:
            EmptyView()
        }
    }
}
