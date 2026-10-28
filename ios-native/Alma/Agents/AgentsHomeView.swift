// The coding agents running in herdr on the Mac: who needs you, then every
// tab by workspace. Reached from the threads list; its pages ride on the
// same navigation path, so a notification can open one directly.

import SwiftUI

/// The ids of agent pages in the threads list's path. A pane's id matches
/// the `herdr:<pane>` thread id its notifications carry.
enum AgentRoute {
    static let home = "herdr"
    static let panePrefix = "herdr:"
    static let tabPrefix = "herdr-tab:"

    static func pane(_ id: String) -> String { panePrefix + id }
    static func tab(_ id: String) -> String { tabPrefix + id }

    static func isAgentPage(_ id: String) -> Bool { id == home || id.hasPrefix(panePrefix) || id.hasPrefix(tabPrefix) }

    @MainActor @ViewBuilder
    static func page(for id: String) -> some View {
        if id == home {
            AgentsHomeView()
        } else if id.hasPrefix(panePrefix) {
            AgentPaneView(paneID: String(id.dropFirst(panePrefix.count)))
        } else {
            AgentTabView(tabID: String(id.dropFirst(tabPrefix.count)))
        }
    }
}

struct AgentsHomeView: View {
    @Environment(AppModel.self) private var app
    @State private var renaming: HerdrTab?
    @State private var newLabel = ""
    @State private var closing: HerdrTab?
    /// The one workspace shown, or empty for all of them.
    @AppStorage("agents.workspace") private var selected = ""

    var body: some View {
        let agents = app.agents
        let snapshot = agents?.snapshot ?? .empty
        List {
            if let agents, !agents.herdrOnline {
                Label("herdr isn't running on this Mac", systemImage: "exclamationmark.triangle")
                    .font(.subheadline)
                    .foregroundStyle(Theme.Text.secondary)
            }
            if snapshot.workspaces.count > 1 {
                WorkspaceBar(snapshot: snapshot, selected: $selected)
                    .listRowInsets(EdgeInsets())
                    .listRowBackground(Color.clear)
            }
            let urgent = snapshot.needsYou.filter { pane in current(snapshot).map { $0.id == pane.workspaceID } ?? true }
            if !urgent.isEmpty {
                Section("Needs you") {
                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: 10) {
                            ForEach(urgent) { pane in
                                NavigationLink(value: AgentRoute.pane(pane.id)) { NeedsYouCard(snapshot: snapshot, pane: pane) }
                                    .buttonStyle(.pressable)
                            }
                        }
                        .padding(.horizontal, Theme.Spacing.gutter)
                        .padding(.vertical, 4)
                    }
                    .listRowInsets(EdgeInsets())
                    .listRowBackground(Color.clear)
                }
            }
            ForEach(shown(snapshot)) { ws in
                Section {
                    ForEach(snapshot.tabs(in: ws)) { tab in
                        NavigationLink(value: route(for: tab, in: snapshot)) { TabRow(snapshot: snapshot, tab: tab) }
                            .contextMenu {
                                Button("Rename", systemImage: "pencil") { newLabel = tab.label; renaming = tab }
                                Button("Close Tab", systemImage: "xmark", role: .destructive) { closing = tab }
                            }
                    }
                } header: {
                    HStack {
                        Text(ws.label)
                        Spacer()
                        Menu {
                            Button("New Claude tab", systemImage: "plus.bubble") {
                                let cwd = snapshot.tabs(in: ws).first.flatMap { snapshot.panes(in: $0).first?.cwd }
                                Task { try? await agents?.newAgentTab(in: ws, cwd: cwd) }
                            }
                        } label: {
                            Image(systemName: "plus.circle")
                        }
                        .accessibilityLabel("New tab in \(ws.label)")
                    }
                }
            }
        }
        .listStyle(.insetGrouped)
        .scrollContentBackground(.hidden)
        .background(Theme.Surface.background.ignoresSafeArea())
        .navigationTitle(current(snapshot)?.label ?? "Agents")
        .navigationBarTitleDisplayMode(.inline)
        .refreshable { agents?.kick() }
        .overlay {
            if agents?.connected != true, snapshot.workspaces.isEmpty {
                ProgressView()
            } else if snapshot.workspaces.isEmpty, agents?.herdrOnline == true {
                ContentUnavailableView("No workspaces", systemImage: "square.stack.3d.up.slash", description: Text("Open herdr on your Mac to start."))
            }
        }
        .alert("Rename tab", isPresented: Binding(get: { renaming != nil }, set: { if !$0 { renaming = nil } })) {
            TextField("Name", text: $newLabel)
            Button("Cancel", role: .cancel) {}
            Button("Rename") {
                if let tab = renaming { Task { try? await agents?.rename(tab, to: newLabel) } }
            }
        }
        .confirmationDialog("Close “\(closing?.label ?? "")”?", isPresented: Binding(get: { closing != nil }, set: { if !$0 { closing = nil } }), titleVisibility: .visible) {
            Button("Close Tab", role: .destructive) {
                if let tab = closing { Task { try? await agents?.close(tab) } }
            }
        } message: {
            Text("Everything running in this tab on your Mac stops.")
        }
    }

    /// The chosen workspace while it still exists.
    private func current(_ snapshot: HerdrSnapshot) -> HerdrWorkspace? { snapshot.workspaces.first { $0.id == selected } }

    private func shown(_ snapshot: HerdrSnapshot) -> [HerdrWorkspace] { current(snapshot).map { [$0] } ?? snapshot.workspaces }

    private func route(for tab: HerdrTab, in snapshot: HerdrSnapshot) -> String {
        let panes = snapshot.panes(in: tab)
        if panes.count == 1, let only = panes.first { return AgentRoute.pane(only.id) }
        return AgentRoute.tab(tab.id)
    }
}

/// One tap to show a single workspace. A dot marks one with an agent
/// waiting on you.
private struct WorkspaceBar: View {
    let snapshot: HerdrSnapshot
    @Binding var selected: String

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 8) {
                    chip("All", id: "", waiting: false)
                    ForEach(snapshot.workspaces) { ws in
                        chip(ws.label, id: ws.id, waiting: snapshot.panes.contains { $0.workspaceID == ws.id && $0.agentStatus == .blocked })
                    }
                }
                .padding(.horizontal, Theme.Spacing.gutter)
                .padding(.vertical, 2)
            }
            .onAppear { proxy.scrollTo(selected, anchor: .center) }
        }
    }

    private func chip(_ title: String, id: String, waiting: Bool) -> some View {
        let on = selected == id
        return Button {
            Haptics.selection()
            withAnimation(Motion.snappy) { selected = id }
        } label: {
            HStack(spacing: 6) {
                if waiting { AgentStatusDot(status: .blocked) }
                Text(title).lineLimit(1)
            }
            .font(.subheadline.weight(on ? .semibold : .regular))
            .foregroundStyle(on ? Theme.Surface.background : Theme.Text.primary)
            .padding(.horizontal, 14)
            .padding(.vertical, 7)
            .background(on ? Theme.Text.primary : Theme.Surface.composer, in: Capsule())
        }
        .buttonStyle(.plain)
        .id(id)
    }
}

private struct TabRow: View {
    let snapshot: HerdrSnapshot
    let tab: HerdrTab

    var body: some View {
        let panes = snapshot.panes(in: tab)
        let lead = panes.first { $0.agent != nil } ?? panes.first
        HStack(spacing: 12) {
            AgentAvatar(pane: lead, status: tab.agentStatus)
            VStack(alignment: .leading, spacing: 2) {
                Text(tab.label.isEmpty ? "Tab \(tab.number)" : tab.label)
                    .font(.body.weight(.medium))
                    .foregroundStyle(Theme.Text.primary)
                    .lineLimit(1)
                Text(subtitle(lead, count: panes.count))
                    .font(.caption)
                    .foregroundStyle(Theme.Text.secondary)
                    .lineLimit(1)
            }
            Spacer(minLength: 0)
            if lead?.agent != nil { StatusAccessory(status: tab.agentStatus) }
        }
        .padding(.vertical, 2)
    }

    private func subtitle(_ pane: HerdrPane?, count: Int) -> String {
        var parts: [String] = []
        if let title = pane?.title, !title.isEmpty, title != tab.label { parts.append(title) }
        if let cwd = pane?.shortCwd { parts.append(cwd) }
        if count > 1 { parts.append("\(count) panes") }
        return parts.joined(separator: " · ")
    }
}

/// The trailing edge of a row: a quiet word for an agent waiting on you, a
/// spinner while it works, a dot when it finished.
private struct StatusAccessory: View {
    let status: AgentStatus

    var body: some View {
        switch status {
        case .blocked:
            HStack(spacing: 5) {
                AgentStatusDot(status: status)
                Text("Needs input").font(.subheadline).foregroundStyle(Theme.Text.secondary)
            }
        case .working:
            ProgressView().controlSize(.small)
        case .done:
            AgentStatusDot(status: status)
        case .idle, .unknown:
            EmptyView()
        }
    }
}

private struct AgentAvatar: View {
    let pane: HerdrPane?
    let status: AgentStatus

    var body: some View {
        RoundedRectangle(cornerRadius: 9, style: .continuous)
            .fill(Theme.Surface.composer)
            .frame(width: 36, height: 36)
            .overlay {
                Image(systemName: pane?.agent == nil ? "terminal" : "sparkle")
                    .font(.system(size: 15, weight: .medium))
                    .foregroundStyle(Theme.Text.secondary)
                    .symbolEffect(.pulse, isActive: status == .working)
            }
    }
}

private struct NeedsYouCard: View {
    let snapshot: HerdrSnapshot
    let pane: HerdrPane

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 6) {
                AgentStatusDot(status: pane.agentStatus)
                Text(pane.agentStatus == .blocked ? "Needs input" : pane.agentStatus.label)
            }
            .font(.caption)
            .foregroundStyle(Theme.Text.secondary)
            Text(pane.displayName)
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(Theme.Text.primary)
                .lineLimit(2)
                .multilineTextAlignment(.leading)
            Spacer(minLength: 0)
            Text([snapshot.workspace(pane.workspaceID)?.label, snapshot.tab(pane.tabID)?.label].compactMap { $0 }.joined(separator: " › "))
                .font(.caption2)
                .foregroundStyle(Theme.Text.secondary)
                .lineLimit(1)
        }
        .padding(12)
        .frame(width: 180, height: 104, alignment: .topLeading)
        .background(Theme.Surface.composer, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
    }
}

/// The panes of a tab with more than one.
struct AgentTabView: View {
    @Environment(AppModel.self) private var app
    let tabID: String

    var body: some View {
        let snapshot = app.agents?.snapshot ?? .empty
        let tab = snapshot.tab(tabID)
        List(tab.map { snapshot.panes(in: $0) } ?? []) { pane in
            NavigationLink(value: AgentRoute.pane(pane.id)) {
                HStack(spacing: 12) {
                    AgentAvatar(pane: pane, status: pane.agentStatus)
                    VStack(alignment: .leading) {
                        Text(pane.displayName).foregroundStyle(Theme.Text.primary).lineLimit(1)
                        Text(pane.shortCwd ?? "").font(.caption).foregroundStyle(Theme.Text.secondary).lineLimit(1)
                    }
                    Spacer(minLength: 0)
                    if pane.agent != nil { StatusAccessory(status: pane.agentStatus) }
                }
            }
        }
        .scrollContentBackground(.hidden)
        .background(Theme.Surface.background.ignoresSafeArea())
        .navigationTitle(tab?.label ?? "Tab")
        .navigationBarTitleDisplayMode(.inline)
        .overlay {
            if tab == nil, app.agents?.connected == true {
                ContentUnavailableView("Tab closed", systemImage: "rectangle.slash")
            }
        }
    }
}
