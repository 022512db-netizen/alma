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
    @State private var creating = false
    @AppStorage("threads.layout") private var layout: ThreadsLayout = .recents
    /// Collapsed project ids, kept per phone (it is a reading preference,
    /// not something to sync with the Mac's sidebar).
    @State private var collapsed: Set<String> = Set(UserDefaults.standard.stringArray(forKey: "threads.collapsedProjects") ?? [])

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

    var body: some View {
        NavigationStack(path: $path) {
            List {
                if app.threadsLoaded && !app.threads.isEmpty {
                    // Scrolls with the list: it is a view option, not chrome.
                    Picker("Layout", selection: $layout) {
                        ForEach(ThreadsLayout.allCases, id: \.self) { Text($0.label).tag($0) }
                    }
                    .pickerStyle(.segmented)
                    .listRowInsets(EdgeInsets(top: 2, leading: Theme.Spacing.gutter, bottom: 4, trailing: Theme.Spacing.gutter))
                    .listRowSeparator(.hidden)
                    .listRowBackground(Color.clear)
                }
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
                    .listRowSeparator(.hidden)
                    .listRowBackground(Color.clear)
                } else if showsGroups {
                    if !pinned.isEmpty {
                        Section {
                            ForEach(pinned) { t in row(t, showProject: true) }
                        } header: {
                            GroupHeader(title: "Pinned", symbol: "pin.fill", count: nil, collapsed: nil)
                        }
                        .listSectionSeparator(.hidden, edges: .top)
                    }
                    ForEach(groups) { g in
                        let isCollapsed = collapsed.contains(g.id) && !searching
                        Section {
                            if !isCollapsed {
                                ForEach(g.threads) { t in row(t, showProject: false) }
                            }
                        } header: {
                            Button { setCollapsed(g.id, !isCollapsed) } label: {
                                GroupHeader(title: g.title, symbol: g.isProject ? nil : "tray", count: g.threads.count, collapsed: isCollapsed)
                            }
                            .buttonStyle(.pressableRow)
                            .accessibilityAddTraits(.isHeader)
                            .accessibilityValue(isCollapsed ? "Collapsed" : "Expanded")
                        }
                        .listSectionSeparator(.hidden, edges: .top)
                    }
                } else {
                    ForEach(filtered) { t in row(t, showProject: true) }
                }
            }
            .listStyle(.plain)
            .listSectionSpacing(10)
            .scrollContentBackground(.hidden)
            .background(Theme.Surface.background.ignoresSafeArea())
            .animation(Motion.snappy, value: layout)
            .onChange(of: layout) { _, _ in Haptics.selection() }
            .refreshable { await app.refreshThreads() }
            .task {
                #if DEBUG
                // Headless screenshot runs: open a thread straight away.
                if path.isEmpty, let id = ProcessInfo.processInfo.environment["ALMA_DEV_OPEN_THREAD"], !id.isEmpty { path.append(id) }
                if ProcessInfo.processInfo.environment["ALMA_DEV_SCREEN"] == "settings" { showSettings = true }
                #endif
            }
            .searchable(text: $query, placement: .navigationBarDrawer(displayMode: .automatic), prompt: "Search")
            .navigationTitle("Chats")
            .navigationBarTitleDisplayMode(.large)
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    Button { showSettings = true } label: { Image(systemName: "gearshape") }
                }
                ToolbarItem(placement: .topBarTrailing) {
                    Button {
                        guard !creating else { return }
                        creating = true
                        Haptics.impact(.light)
                        Task {
                            defer { creating = false }
                            if let t = try? await app.createThread(title: ChatThread.untitled) { path.append(t.id) }
                        }
                    } label: { Image(systemName: "square.and.pencil") }
                    .disabled(!app.status.isOnline)
                }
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
    @ViewBuilder
    fileprivate func row(_ t: ChatThread, showProject: Bool) -> some View {
        NavigationLink(value: t.id) {
            ThreadRow(thread: t, project: showProject ? app.workspace(for: t)?.displayName : nil)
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

/// Section header for a project: monogram, name, count, disclosure.
struct GroupHeader: View {
    let title: String
    /// Symbol instead of a monogram, for the non-project sections.
    let symbol: String?
    let count: Int?
    /// nil = not collapsible.
    let collapsed: Bool?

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
            if let collapsed {
                Image(systemName: "chevron.down")
                    .font(.caption2.weight(.semibold))
                    .foregroundStyle(.tertiary)
                    .rotationEffect(.degrees(collapsed ? -90 : 0))
            }
        }
        .padding(.vertical, 6)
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
        .padding(.vertical, 4)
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
