// Root screen: the thread list. Search, swipe actions, a new-chat button
// and a quiet connection line under the title.

import SwiftUI
import UIKit

enum ThreadsLayout: String, CaseIterable {
    case recents, projects
    var label: String { self == .recents ? "Recents" : "Projects" }
}

struct ThreadsView: View {
    @Environment(AppModel.self) private var app
    @Environment(\.horizontalSizeClass) private var sizeClass
    /// The open pages: on a phone the whole stack; on an iPad (two
    /// columns) the first is the page beside the list and the rest are
    /// stacked over it in the detail column.
    @State private var path: [String] = []
    @State private var query = ""
    @State private var showSettings = false
    @State private var reordering = false
    @State private var rename = RenameDraft()

    /// A tapped notification lands on its conversation, whatever was open:
    /// the stack becomes that one page, a sheet over it goes away.
    private func openRequestedThread() {
        guard let id = app.requestedThreadId else { return }
        app.requestedThreadId = nil
        showSettings = false
        // An agent's notification opens it over the agents list.
        // The agents' indexes, opened from the agents page's menu, too.
        let overAgents = id.hasPrefix(AgentRoute.panePrefix) || id == AgentRoute.spaces || id == AgentRoute.allAgents
        let target = overAgents ? [AgentRoute.home, id] : [id]
        if path != target { path = target }
    }
    @AppStorage("threads.layout") private var layout: ThreadsLayout = .recents
    /// Collapsed project ids, kept per phone (it is a reading preference,
    /// not something to sync with the Mac's sidebar).
    @State private var collapsed: Set<String> = Set(UserDefaults.standard.stringArray(forKey: "threads.collapsedProjects") ?? [])
    /// Pull-to-refresh, by hand: the system control would sit above the
    /// title, but the list is what is reloading, so the spinner belongs at
    /// the top of the list, and only the list moves under the fixed
    /// chrome (title, search, layout switch). The first row reports where
    /// it sits against the bottom of that chrome; past the threshold the
    /// pull is armed, and letting go (the offset falling back) starts the
    /// refresh.
    @State private var listTop: CGFloat = 0
    @State private var pullArmed = false
    @State private var refreshing = false
    private let pullThreshold: CGFloat = 84
    private let refreshRoom: CGFloat = 36

    /// Projects a new chat can be started in: root, durable workspaces.
    private var projects: [Workspace] {
        ThreadGrouping.ordered(app.projectWorkspaces, order: app.projectOrder, id: \.id, name: \.displayName)
    }

    private var searching: Bool { !query.trimmingCharacters(in: .whitespaces).isEmpty }

    private var filtered: [ChatThread] {
        let q = query.trimmingCharacters(in: .whitespaces)
        let base = app.threads
        guard !q.isEmpty else { return base }
        return base.filter { t in
            t.displayTitle.localizedCaseInsensitiveContains(q)
                || (app.workspace(for: t)?.displayName.localizedCaseInsensitiveContains(q) ?? false)
        }
    }

    private func isFolded(_ g: ThreadGrouping.Group) -> Bool { collapsed.contains(g.id) && !searching }

    private var groups: [ThreadGrouping.Group] { ThreadGrouping.groups(threads: filtered, workspaces: app.workspaces, order: app.projectOrder) }
    private var pinned: [ChatThread] { searching ? [] : ThreadGrouping.pinned(app.threads) }
    /// With no projects at all, section headers would only add noise.
    private var showsGroups: Bool { layout == .projects && groups.contains(where: \.isProject) }

    private func setCollapsed(_ id: String, _ on: Bool) {
        Haptics.selection()
        withAnimation(Motion.snappy) {
            if on { collapsed.insert(id) } else { collapsed.remove(id) }
        }
        UserDefaults.standard.set(Array(collapsed).sorted(), forKey: "threads.collapsedProjects")
    }

    private func newChat(in workspaceId: String?) {
        // Open the page now; the server row is created behind it so a
        // slow relay never holds the tap.
        Haptics.impact(.light)
        // Whatever was open beside the list on an iPad gives way; on a
        // phone the list only shows with nothing open.
        path = [app.newDraftThread(workspaceId: workspaceId)]
    }

    private func pulled(to y: CGFloat) {
        guard !refreshing, listTop > 0 else { return }
        let d = y - listTop
        if !pullArmed, d > pullThreshold {
            pullArmed = true
            Haptics.impact(.light)
        } else if pullArmed, d < pullThreshold - 24 {
            pullArmed = false
            startRefresh()
        }
    }

    private func startRefresh() {
        withAnimation(Motion.snappy) { refreshing = true }
        Task {
            let started = Date()
            await app.refreshThreads()
            // Long enough to read as "it refreshed", even on a fast relay.
            let remaining = 0.7 - Date().timeIntervalSince(started)
            if remaining > 0 { try? await Task.sleep(for: .seconds(remaining)) }
            withAnimation(Motion.snappy) { refreshing = false }
        }
    }

    /// Two columns: a regular-width iPad, the list beside the open page.
    private var split: Bool { sizeClass == .regular }

    /// The list's highlighted row on an iPad: the page beside it. Picking
    /// a row opens that page alone, like the phone's list does.
    private var selection: Binding<String?> {
        Binding(get: { path.first }, set: { id in path = id.map { [$0] } ?? [] })
    }

    /// The pages stacked over the first one in the detail column.
    private var detailPath: Binding<[String]> {
        Binding(get: { Array(path.dropFirst()) }, set: { path = Array(path.prefix(1)) + $0 })
    }

    @ViewBuilder
    private func page(_ id: String) -> some View {
        if AgentRoute.isAgentPage(id) {
            AgentRoute.page(for: id)
        } else {
            ChatView(model: app.threadModel(for: id))
        }
    }

    /// On an iPad the agents take the list's place: herdr's spaces and
    /// tabs beside the agent that's open, `[home, page, …]` in `path`.
    private var inAgents: Bool { path.first == AgentRoute.home }

    /// A row tapped in the agents list opens its page beside it, alone.
    private var agentsListPath: Binding<[String]> {
        Binding(get: { [] }, set: { ids in if let id = ids.last { path = [AgentRoute.home, id] } })
    }

    private var agentSelection: Binding<String?> {
        Binding(get: { path.count > 1 ? path[1] : nil }, set: { id in path = [AgentRoute.home] + (id.map { [$0] } ?? []) })
    }

    private var agentsDetailPath: Binding<[String]> {
        Binding(get: { Array(path.dropFirst(2)) }, set: { path = Array(path.prefix(2)) + $0 })
    }

    var body: some View {
        Group {
            if split {
                NavigationSplitView {
                    Group {
                        if inAgents { agentsList } else { threadList }
                    }
                    .navigationSplitViewColumnWidth(min: 300, ideal: 340, max: 420)
                } detail: {
                    if inAgents {
                        NavigationStack(path: agentsDetailPath) {
                            Group {
                                if path.count > 1 {
                                    page(path[1]).id(path[1])
                                } else {
                                    ContentUnavailableView("No agent open", systemImage: "sparkles.rectangle.stack",
                                                           description: Text("Pick a chat on the left."))
                                        .background(Theme.Surface.background.ignoresSafeArea())
                                }
                            }
                            .navigationDestination(for: String.self) { page($0) }
                        }
                    } else {
                        NavigationStack(path: detailPath) {
                            Group {
                                if let first = path.first {
                                    page(first).id(first)
                                } else {
                                    ContentUnavailableView("No chat open", systemImage: "bubble.left.and.text.bubble.right",
                                                           description: Text("Pick a chat, or start a new one."))
                                        .background(Theme.Surface.background.ignoresSafeArea())
                                }
                            }
                            .navigationDestination(for: String.self) { page($0) }
                        }
                    }
                }
            } else {
                NavigationStack(path: $path) {
                    threadList
                        .navigationDestination(for: String.self) { page($0) }
                }
            }
        }
        .tint(Theme.accent)
        // A notification or a menu opens its page while the list is showing.
        .onChange(of: app.requestedThreadId) { _, _ in if split && inAgents { openRequestedThread() } }
    }

    /// The agents' own list in the sidebar, with the way back to the chats.
    private var agentsList: some View {
        NavigationStack(path: agentsListPath) {
            AgentsHomeView()
                .environment(\.agentSidebarSelection, agentSelection)
                .navigationDestination(for: String.self) { _ in EmptyView() }
                .toolbar {
                    ToolbarItem(placement: .topBarLeading) {
                        Button { path = [] } label: { Label("Chats", systemImage: "chevron.backward") }
                            .labelStyle(.titleAndIcon)
                    }
                }
        }
    }

    private var threadList: some View {
        Group {
            if split {
                List(selection: selection) { rows }
            } else {
                List { rows }
            }
        }
        .listStyle(.plain)
        .listSectionSpacing(0)
        // A plain list pads every row up to 44pt and centres it, which
        // gave each title line a different gap above and below; the
        // rows here size themselves.
        .environment(\.defaultMinListRowHeight, 0)
        .scrollContentBackground(.hidden)
        .background(Theme.Surface.background.ignoresSafeArea())
        .animation(Motion.snappy, value: layout)
        .onChange(of: layout) { _, _ in Haptics.selection() }
        .task {
            #if DEBUG
            // Headless screenshot runs: open a thread straight away.
            if path.isEmpty, let id = ProcessInfo.processInfo.environment["ALMA_DEV_OPEN_THREAD"], !id.isEmpty { app.requestedThreadId = id }
            if ProcessInfo.processInfo.environment["ALMA_DEV_SCREEN"] == "settings" || ProcessInfo.processInfo.environment["ALMA_DEV_SCREEN"] == "addmac" { showSettings = true }
            if ProcessInfo.processInfo.environment["ALMA_DEV_SCREEN"] == "projectorder" { reordering = true }
            // Stand-in for tapping a notification (the headless simulator
            // shows no banners): the same call the delegate makes.
            if let id = ProcessInfo.processInfo.environment["ALMA_DEV_NOTIFY_THREAD"], !id.isEmpty {
                Task { try? await Task.sleep(for: .seconds(2)); app.open(threadId: id) }
            }
            #endif
            // A notification tapped before this list existed (cold launch).
            openRequestedThread()
        }
        .onChange(of: app.requestedThreadId) { _, _ in openRequestedThread() }
        .searchable(text: $query, placement: .navigationBarDrawer(displayMode: .always), prompt: "Search")
        .routeTitle("Alma")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .topBarLeading) {
                Button { showSettings = true } label: { Image(systemName: "gearshape") }
            }
            if app.agents?.available == true {
                ToolbarItem(placement: .topBarTrailing) {
                    Button { path = [AgentRoute.home] } label: {
                        Image(systemName: "sparkles.rectangle.stack")
                            .overlay(alignment: .topTrailing) {
                                if app.agents?.snapshot.anyBlocked == true {
                                    Circle().fill(.orange).frame(width: 7, height: 7).offset(x: 3, y: -2)
                                }
                            }
                    }
                    .accessibilityLabel("Agents")
                }
            }
            ToolbarItem(placement: .topBarTrailing) {
                // Tap: a new chat. Hold: a new chat in a project.
                Menu {
                    ForEach(projects) { ws in
                        Button { newChat(in: ws.id) } label: { Label(ws.displayName, systemImage: "folder") }
                    }
                } label: {
                    Image(systemName: "square.and.pencil")
                } primaryAction: {
                    newChat(in: nil)
                }
                .disabled(!app.status.isOnline)
            }
        }
        .safeAreaInset(edge: .top, spacing: 0) {
            // Chrome above the list: the layout switch, and while
            // refreshing, the spinner in the room it opens up. Pulling
            // moves the list underneath, not this.
            VStack(spacing: 0) {
                if app.threadsLoaded && !app.threads.isEmpty {
                    Picker("Layout", selection: $layout) {
                        ForEach(ThreadsLayout.allCases, id: \.self) { Text($0.label).tag($0) }
                    }
                    .pickerStyle(.segmented)
                    .padding(.horizontal, Theme.Spacing.gutter)
                    .padding(.top, 2)
                    .padding(.bottom, 6)
                }
                if refreshing {
                    ProgressView().controlSize(.small).tint(Theme.Text.secondary)
                        .frame(maxWidth: .infinity)
                        .frame(height: refreshRoom)
                        .transition(.opacity)
                }
            }
            .frame(maxWidth: .infinity)
            // Rows scroll under this band. Kept inside the safe area:
            // a background that spills upward would cover the title.
            .background(Theme.Surface.background, ignoresSafeAreaEdges: [])
            .onGeometryChange(for: CGFloat.self) { $0.frame(in: .global).maxY } action: { listTop = $0 }
        }
        .sheet(isPresented: $showSettings) { SettingsView() }
        .sheet(isPresented: $reordering) { ProjectOrderView() }
        .renameThreadAlert($rename)
    }

    @ViewBuilder
    private var rows: some View {
        if !app.threadsLoaded {
            ForEach(0..<6, id: \.self) { _ in
                ThreadRowSkeleton()
            }
            .listRowBackground(Color.clear)
        } else if filtered.isEmpty {
            ContentUnavailableView(
                query.isEmpty ? "No chats yet" : "No results",
                systemImage: query.isEmpty ? "bubble.left.and.text.bubble.right" : "magnifyingglass",
                description: Text(query.isEmpty ? "Start one below." : "Try another search.")
            )
            .pullProbe(true) { pulled(to: $0) }
            .listRowSeparator(.hidden)
            .listRowBackground(Color.clear)
        } else if showsGroups {
            // Group titles are ordinary rows, not section headers: a
            // plain list pads a header like a cell on both sides and
            // pins it, which left every project floating in space.
            if !pinned.isEmpty {
                GroupHeader(title: "Pinned", count: nil, collapsed: nil, gap: GroupHeader.firstGap)
                    .pullProbe(true) { pulled(to: $0) }
                    .listRowInsets(Self.rowInsets)
                    .listRowSeparator(.hidden)
                    .listRowBackground(Color.clear)
                ForEach(pinned) { t in
                    row(t, showProject: true, last: t.id == pinned.last?.id)
                }
            }
            let all = groups
            ForEach(Array(all.enumerated()), id: \.element.id) { i, g in
                let isCollapsed = isFolded(g)
                // A title right under another collapsed title has no
                // chats to close off, so it follows at the tight gap.
                let gap = i == 0 ? (pinned.isEmpty ? GroupHeader.firstGap : GroupHeader.groupGap)
                    : (isFolded(all[i - 1]) ? GroupHeader.stackedGap : GroupHeader.groupGap)
                Button { setCollapsed(g.id, !isCollapsed) } label: {
                    GroupHeader(title: g.title, count: g.threads.count, collapsed: isCollapsed,
                                gap: gap, muted: !g.isProject)
                }
                .buttonStyle(.pressableRow)
                .accessibilityAddTraits(.isHeader)
                .accessibilityValue(isCollapsed ? "Collapsed" : "Expanded")
                .contextMenu {
                    if g.isProject && app.status.isOnline {
                        Button { newChat(in: g.id) } label: { Label("New Chat in \(g.title)", systemImage: "square.and.pencil") }
                    }
                    Button { setCollapsed(g.id, !isCollapsed) } label: {
                        Label(isCollapsed ? "Expand" : "Collapse", systemImage: isCollapsed ? "chevron.down" : "chevron.up")
                    }
                    if g.isProject && projects.count > 1 {
                        Button { reordering = true } label: { Label("Reorder Projects…", systemImage: "arrow.up.arrow.down") }
                    }
                }
                .pullProbe(pinned.isEmpty && i == 0) { pulled(to: $0) }
                .listRowInsets(Self.rowInsets)
                .listRowSeparator(.hidden)
                .listRowBackground(Color.clear)
                if !isCollapsed {
                    ForEach(g.threads) { t in
                        row(t, showProject: false, last: t.id == g.threads.last?.id)
                    }
                }
            }
        } else {
            ForEach(filtered) { t in row(t, showProject: true, probe: t.id == filtered.first?.id) }
        }
    }
}

extension ThreadsView {
    /// Group titles share the rows' side inset, so a title and the titles
    /// under it start on the same x.
    fileprivate static let rowInsets = EdgeInsets(top: 0, leading: Theme.Spacing.gutter, bottom: 0, trailing: Theme.Spacing.gutter)
    /// Chat rows: a touch tighter than the system cell, so a title line
    /// sits close over its first chat instead of floating between groups.
    fileprivate static let chatInsets = EdgeInsets(top: 9, leading: Theme.Spacing.gutter, bottom: 9, trailing: Theme.Spacing.gutter)

    /// `last`: the row closes its group, so no hairline trails it into the
    /// gap before the next title; the group's own edges are its whitespace.
    @ViewBuilder
    fileprivate func row(_ t: ChatThread, showProject: Bool, probe: Bool = false, last: Bool = false) -> some View {
        NavigationLink(value: t.id) {
            ThreadRow(thread: t, project: showProject ? app.workspace(for: t)?.displayName : nil)
                .pullProbe(probe) { pulled(to: $0) }
        }
        .listRowInsets(Self.chatInsets)
        // The page's first row meets the chrome above it with whitespace,
        // not a hairline; the group's last row leaves the same way.
        .listRowSeparator(probe ? .hidden : .automatic, edges: .top)
        .listRowSeparator(last ? .hidden : .automatic, edges: .bottom)
        .contextMenu {
            Button { rename.begin(t.id, title: t.title) } label: { Label("Rename", systemImage: "pencil") }
                .disabled(!app.status.isOnline)
            Button { copyReference(t) } label: { Label("Copy Reference", systemImage: "at") }
            Button { Task { await app.toggleFavorite(t) } } label: {
                Label(t.isFavorited ? "Unfavorite" : "Favorite", systemImage: t.isFavorited ? "star.slash" : "star")
            }
            Button(role: .destructive) { Task { await app.deleteThread(t.id) } } label: { Label("Delete", systemImage: "trash") }
        }
        .swipeActions(edge: .trailing, allowsFullSwipe: true) {
            Button(role: .destructive) {
                Haptics.impact(.medium)
                Task { await app.deleteThread(t.id) }
            } label: { Label("Delete", systemImage: "trash") }
        }
        .swipeActions(edge: .leading) {
            Button {
                Haptics.selection()
                Task { await app.toggleFavorite(t) }
            } label: { Label(t.isFavorited ? "Unfavorite" : "Favorite", systemImage: t.isFavorited ? "star.slash" : "star") }
            .tint(.orange)
        }
        .listRowBackground(Color.clear)
    }
}

private extension View {
    /// Reports where this row sits on screen, for pull detection. Only
    /// the first row probes; the rest resolve to a constant. Global
    /// coordinates, because the chrome above the list is measured in the
    /// same space and a named space does not reach into a safe-area inset.
    func pullProbe(_ enabled: Bool, _ report: @escaping (CGFloat) -> Void) -> some View {
        onGeometryChange(for: CGFloat.self) { enabled ? $0.frame(in: .global).minY : 0 } action: { if enabled { report($0) } }
    }
}

/// A group's title line: the name, how many chats it holds, and a
/// disclosure. Text only — a project is its name, and any badge in front
/// of it competed with the chats underneath for attention.
struct GroupHeader: View {
    let title: String
    let count: Int?
    /// nil = not collapsible.
    let collapsed: Bool?
    /// Whitespace above the title: `firstGap` under the chrome, `groupGap`
    /// after a group's last chat, `stackedGap` under a collapsed title.
    var gap: CGFloat = GroupHeader.groupGap
    /// The catch-all group ("No project") is a fact about the chats, not a
    /// place the reader named; it steps back a shade.
    var muted = false

    static let firstGap: CGFloat = 8
    static let groupGap: CGFloat = 22
    static let stackedGap: CGFloat = 16
    /// Title to its first chat.
    static let titleGap: CGFloat = 2

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Text(title)
                .font(.title3.weight(.semibold))
                .foregroundStyle(muted ? Theme.Text.secondary : Theme.Text.primary)
                .lineLimit(1)
            Spacer(minLength: 12)
            if let count {
                Text("\(count)")
                    .font(.subheadline.monospacedDigit())
                    .foregroundStyle(Theme.Text.secondary)
            }
            if let collapsed {
                Image(systemName: "chevron.down")
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(Theme.Text.tertiary)
                    .rotationEffect(.degrees(collapsed ? -90 : 0))
                    .frame(width: 14)
            }
        }
        .padding(.top, gap)
        .padding(.bottom, GroupHeader.titleGap)
        .contentShape(Rectangle())
        .textCase(nil)
    }
}

struct ThreadRow: View {
    let thread: ChatThread
    var project: String? = nil

    var body: some View {
        HStack(spacing: 12) {
            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 6) {
                    if thread.isFavorited {
                        Image(systemName: "star.fill").font(.caption2).foregroundStyle(.orange)
                    }
                    Text(thread.displayTitle)
                        .font(.body.weight(.medium))
                        .lineLimit(1)
                }
                HStack(spacing: 6) {
                    if let project {
                        Text(project).lineLimit(1).layoutPriority(1)
                        Text("·")
                    }
                    if thread.isGenerating {
                        GeneratingDot()
                        Text("Working…").foregroundStyle(Theme.accent)
                    } else {
                        Text(thread.updatedAt, format: .relative(presentation: .named))
                    }
                }
                .font(.subheadline)
                .foregroundStyle(.secondary)
                .lineLimit(1)
            }
            Spacer(minLength: 0)
        }
        .padding(.vertical, 2)
    }
}

struct ThreadRowSkeleton: View {
    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            RoundedRectangle(cornerRadius: 4).fill(Theme.Surface.code).frame(width: 200, height: 14)
            RoundedRectangle(cornerRadius: 4).fill(Theme.Surface.code).frame(width: 90, height: 11)
        }
        .padding(.vertical, 6)
        .redacted(reason: .placeholder)
    }
}

struct GeneratingDot: View {
    @State private var on = false
    var body: some View {
        Circle()
            .fill(Theme.accent)
            .frame(width: 7, height: 7)
            .opacity(on ? 1 : 0.35)
            .animation(.easeInOut(duration: 0.9).repeatForever(autoreverses: true), value: on)
            .onAppear { on = true }
    }
}

extension ThreadsView {
    /// `@[title](alma://thread/<id>)`: pasted into a composer (here or on the
    /// Mac) it becomes an @ reference to this chat.
    func copyReference(_ t: ChatThread) {
        let label = ComposerReferences.sanitizeLabel(t.title.isEmpty ? "Untitled" : t.title)
        UIPasteboard.general.string = "@[\(label)](alma://thread/\(t.id))"
        Haptics.selection()
    }
}
