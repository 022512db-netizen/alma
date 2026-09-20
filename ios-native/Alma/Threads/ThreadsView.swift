// Root screen: the thread list. Search, swipe actions, a new-chat button
// and a quiet connection line under the title.

import SwiftUI

enum ThreadsLayout: String, CaseIterable {
    case recents, projects
    var label: String { self == .recents ? "Recents" : "Projects" }
}

struct ThreadsView: View {
    @Environment(AppModel.self) private var app
    @State private var path: [String] = []
    @State private var query = ""
    @State private var showSettings = false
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
        app.workspaces
            .filter { !$0.isSession && !$0.isTemporary && !$0.isWorktree && $0.parentWorkspaceId == nil }
            .sorted { $0.displayName.localizedCaseInsensitiveCompare($1.displayName) == .orderedAscending }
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

    private var groups: [ThreadGrouping.Group] { ThreadGrouping.groups(threads: filtered, workspaces: app.workspaces) }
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
        path.append(app.newDraftThread(workspaceId: workspaceId))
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

    var body: some View {
        NavigationStack(path: $path) {
            List {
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
                        Section {
                            GroupHeader(title: "Pinned", symbol: "pin.fill", count: nil, collapsed: nil)
                                .pullProbe(true) { pulled(to: $0) }
                                .listRowInsets(Self.headerInsets)
                                .listRowSeparator(.hidden)
                                .listRowBackground(Color.clear)
                            ForEach(pinned) { t in row(t, showProject: true) }
                        }
                    }
                    ForEach(groups) { g in
                        let isCollapsed = collapsed.contains(g.id) && !searching
                        Section {
                            Button { setCollapsed(g.id, !isCollapsed) } label: {
                                GroupHeader(title: g.title, symbol: g.isProject ? nil : "tray", count: g.threads.count, collapsed: isCollapsed,
                                            onNew: g.isProject && app.status.isOnline ? { newChat(in: g.id) } : nil)
                            }
                            .buttonStyle(.pressableRow)
                            .accessibilityAddTraits(.isHeader)
                            .accessibilityValue(isCollapsed ? "Collapsed" : "Expanded")
                            .pullProbe(pinned.isEmpty && g.id == groups.first?.id) { pulled(to: $0) }
                            .listRowInsets(Self.headerInsets)
                            .listRowSeparator(.hidden)
                            .listRowBackground(Color.clear)
                            if !isCollapsed {
                                ForEach(g.threads) { t in row(t, showProject: false) }
                            }
                        }
                    }
                } else {
                    ForEach(filtered) { t in row(t, showProject: true, probe: t.id == filtered.first?.id) }
                }
            }
            .listStyle(.plain)
            .listSectionSpacing(0)
            .scrollContentBackground(.hidden)
            .background(Theme.Surface.background.ignoresSafeArea())
            .animation(Motion.snappy, value: layout)
            .onChange(of: layout) { _, _ in Haptics.selection() }
            .task {
                #if DEBUG
                // Headless screenshot runs: open a thread straight away.
                if path.isEmpty, let id = ProcessInfo.processInfo.environment["ALMA_DEV_OPEN_THREAD"], !id.isEmpty { path.append(id) }
                if ProcessInfo.processInfo.environment["ALMA_DEV_SCREEN"] == "settings" { showSettings = true }
                #endif
            }
            .searchable(text: $query, placement: .navigationBarDrawer(displayMode: .always), prompt: "Search")
            .navigationTitle("Alma")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    Button { showSettings = true } label: { Image(systemName: "gearshape") }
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
            .safeAreaInset(edge: .top, spacing: 0) { ConnectionBanner() }
            .navigationDestination(for: String.self) { id in
                ChatView(model: app.threadModel(for: id))
            }
            .sheet(isPresented: $showSettings) { SettingsView() }
        }
        .tint(Theme.accent)
    }
}

extension ThreadsView {
    /// Group titles sit on the rows' own side inset and set their vertical
    /// rhythm themselves.
    fileprivate static let headerInsets = EdgeInsets(top: 0, leading: 20, bottom: 0, trailing: 20)

    @ViewBuilder
    fileprivate func row(_ t: ChatThread, showProject: Bool, probe: Bool = false) -> some View {
        NavigationLink(value: t.id) {
            ThreadRow(thread: t, project: showProject ? app.workspace(for: t)?.displayName : nil)
                .pullProbe(probe) { pulled(to: $0) }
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

/// Section header for a project: monogram, name, count, disclosure.
struct GroupHeader: View {
    let title: String
    /// Symbol instead of a monogram, for the non-project sections.
    let symbol: String?
    let count: Int?
    /// nil = not collapsible.
    let collapsed: Bool?
    /// Starts a chat in this project, when it is one.
    var onNew: (() -> Void)? = nil

    var body: some View {
        HStack(spacing: 10) {
            ZStack {
                RoundedRectangle(cornerRadius: 6, style: .continuous)
                    .fill(symbol == nil ? Theme.accent.opacity(0.14) : Theme.Surface.code)
                if let symbol {
                    Image(systemName: symbol).font(.system(size: 10, weight: .semibold)).foregroundStyle(.secondary)
                } else {
                    Text(String(title.prefix(1)).uppercased())
                        .font(.system(size: 11, weight: .bold, design: .rounded))
                        .foregroundStyle(Theme.accent)
                }
            }
            .frame(width: 22, height: 22)
            Text(title)
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(.primary)
                .lineLimit(1)
            if let count {
                Text("\(count)")
                    .font(.caption.monospacedDigit())
                    .foregroundStyle(.secondary)
            }
            Spacer(minLength: 0)
            if let onNew {
                Button(action: onNew) {
                    Image(systemName: "square.and.pencil")
                        .font(.footnote.weight(.medium))
                        .foregroundStyle(Theme.Text.secondary)
                        .frame(width: 28, height: 28)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.pressable)
                .accessibilityLabel("New chat in \(title)")
            }
            if let collapsed {
                Image(systemName: "chevron.down")
                    .font(.caption2.weight(.semibold))
                    .foregroundStyle(.tertiary)
                    .rotationEffect(.degrees(collapsed ? -90 : 0))
            }
        }
        // Room above, where the previous group ends; the first row follows
        // closely.
        .padding(.top, 16)
        .padding(.bottom, 4)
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

/// A single quiet line that only appears when something is wrong.
struct ConnectionBanner: View {
    @Environment(AppModel.self) private var app

    var body: some View {
        switch app.status {
        case .online, .unpaired:
            EmptyView()
        case .connecting:
            line("Connecting to your Mac…", icon: "dot.radiowaves.left.and.right", color: .secondary)
        case .offline(let msg):
            line(msg, icon: "wifi.exclamationmark", color: .orange)
        }
    }

    private func line(_ text: String, icon: String, color: Color) -> some View {
        HStack(spacing: 6) {
            Image(systemName: icon).font(.caption)
            Text(text).font(.caption)
            Spacer()
            Button("Retry") { app.resume() }.font(.caption.weight(.semibold))
        }
        .foregroundStyle(color)
        .padding(.horizontal, Theme.Spacing.gutter)
        .padding(.vertical, 6)
        .background(Theme.Surface.grouped)
    }
}
