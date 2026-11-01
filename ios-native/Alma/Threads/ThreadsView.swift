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
    /// The computer's desktop, a tap away rather than inside an agent pane.
    @State private var desktop: ScreenLiveModel?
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

    /// Two columns: a regular-width window (an iPad, an open iPhone Duo),
    /// the list beside the open page.
    private var split: Bool { sizeClass == .regular }
    /// The window's width, for the list column: an open iPhone Duo held
    /// upright is regular width at under 700 points, where a full-width
    /// list would leave the page half the screen.
    @State private var width: CGFloat = 1024
    /// A sidebar with no room for all five buttons (an open iPhone Duo's,
    /// an iPad mini's): past that the bar folds
    /// them all, the Agents button with them, into one "…" menu. Read off
    /// the column as laid out: the split view can set it narrower than
    /// asked (an open Duo held sideways got 260 for 340).
    private var narrowBar: Bool { split && (shownListWidth > 0 ? shownListWidth : listWidth) < 330 }
    @State private var shownListWidth: CGFloat = 0
    private func defaultListWidth(_ w: CGFloat) -> CGFloat { w < 820 ? max(260, (w * 0.4).rounded(.down)) : 340 }
    /// As wide as the list may be dragged: 40% of the window. Give the
    /// page less than the other 60% and the split view stops setting it
    /// beside the list, lays it full-window beneath the list instead, and
    /// doesn't come back when the list narrows again.
    private func maxListWidth(_ w: CGFloat) -> CGFloat { max(260, min(520, (w * 0.4).rounded(.down))) }
    /// The width the reader dragged the list to (0: never dragged), kept
    /// across launches; and the width while a drag is under way.
    @AppStorage("threadListWidth") private var draggedListWidth: Double = 0
    @State private var dragListWidth: CGFloat?
    private var listWidth: CGFloat { listWidth(in: width) }
    /// The list's width in a window `w` wide. Worked out from the width
    /// this very layout pass hands down, not from `width` (set only after
    /// the pass): the first frame the Duo lays out open is the one the
    /// system's transition carries, and that frame must already keep the
    /// page at its folded width.
    private func listWidth(in w: CGFloat) -> CGFloat {
        if dragListWidth != nil { return settledListWidth(w) }
        if let glide = glideListWidth { return glide }
        if holding { return heldListWidth(w) }
        return settledListWidth(w)
    }
    private func settledListWidth(_ w: CGFloat) -> CGFloat {
        let chosen = dragListWidth ?? (draggedListWidth > 0 ? draggedListWidth : defaultListWidth(w))
        return min(max(chosen, 260), maxListWidth(w))
    }
    /// Whether the list is showing. Held here: left to itself, the split
    /// view hid the sidebar on every pick and then slid it straight back.
    @State private var columns: NavigationSplitViewVisibility = .all

    /// An iPhone Duo. The system plays the opening and closing itself:
    /// the app is resized, and the half that swings into view comes up
    /// out of a blur under the turning glass. The app's part is to stay
    /// put under it: one split view whether folded (collapsed to a stack
    /// on the outer display) or open, so the page is never torn down and
    /// rebuilt; and on opening the page keeps the width it had folded
    /// while the list fills the half that swung in. Only once the hinge
    /// is flat does the list glide to its own width; closing glides it
    /// back first, so the page goes back to the outer display as it is.
    private static var folds: Bool { OrientationLock.isDuo }
    /// The list and the page in a split view, collapsed or not.
    private var usesSplit: Bool { split || Self.folds }
    /// The page's width on the outer display.
    @State private var foldedWidth: CGFloat = 0
    /// Open and the list has glided to its own width. Until then (on by
    /// default, from the very first open frame) the page keeps the folded
    /// width and the list takes the rest.
    @State private var released = false
    @State private var glideListWidth: CGFloat?
    @State private var glideTask: Task<Void, Never>?
    /// The hinge's pose; nil before it reports (or with no hinge).
    @State private var hinge: HingePose?
    @State private var openedAt: Date?

    private var holding: Bool { Self.folds && split && !released && foldedWidth > 0 && columns != .detailOnly }
    /// How firmly the page is held at the folded width while a glide runs:
    /// 1 held, 0 free.
    @State private var glideHold: CGFloat?
    /// The detail column's width as laid out.
    @State private var detailWidth: CGFloat = 0

    /// The page's own width while the Duo opens or closes. Set on the page
    /// itself, not left to the column: the split view keeps its sidebar
    /// no narrower than its own minimum whatever width it is asked for, so
    /// a held list of 200 came out wider and the page shrank. The page sits
    /// at the trailing edge, where the outer display was, at the width it
    /// had there; whatever the column has over is the page's background.
    private var pageHoldWidth: CGFloat? {
        guard Self.folds, split, foldedWidth > 0, columns != .detailOnly else { return nil }
        let h = glideHold ?? (holding ? 1 : 0)
        guard h > 0 else { return nil }
        guard detailWidth > 0 else { return foldedWidth }
        return (detailWidth + (foldedWidth - detailWidth) * h).rounded()
    }
    private func heldListWidth(_ w: CGFloat) -> CGFloat { min(max(w - foldedWidth, 200), maxListWidth(w)) }

    /// Glides the list to `target` by hand: the split view follows a
    /// column width set frame by frame (as under a drag) but jumps on an
    /// animated one. `thenHold`: keep the page at the folded width after.
    private func glideList(to target: @escaping @MainActor () -> CGFloat, after delay: Double = 0, thenHold: Bool) {
        guard Self.folds, foldedWidth > 0, columns != .detailOnly else { return }
        glideTask?.cancel()
        glideTask = Task { @MainActor in
            if delay > 0 { try? await Task.sleep(for: .seconds(delay)) }
            guard !Task.isCancelled, split else { return }
            let from = listWidth
            let to = target()
            glideListWidth = from
            glideHold = thenHold ? 0 : 1
            let clock = ContinuousClock()
            let start = clock.now
            let duration = 0.45
            while !Task.isCancelled {
                let t = min(1, (clock.now - start) / .seconds(duration))
                let eased = t < 0.5 ? 4 * t * t * t : 1 - pow(-2 * t + 2, 3) / 2
                glideListWidth = (from + (to - from) * eased).rounded()
                glideHold = thenHold ? eased : 1 - eased
                if t >= 1 { break }
                try? await Task.sleep(for: .milliseconds(8))
            }
            if Task.isCancelled { return }
            released = !thenHold
            glideListWidth = nil
            glideHold = nil
        }
    }

    private func sizeClassChanged(opened: Bool) {
        glideTask?.cancel()
        glideListWidth = nil
        glideHold = nil
        guard opened else {
            released = false
            openedAt = nil
            return
        }
        openedAt = .now
        // Flat already (or a hinge that never reports): let the system's
        // own transition play out, then glide. Still turning: the glide
        // waits for the hinge to lie flat.
        switch hinge {
        case .flat: glideList(to: { settledListWidth(width) }, after: 0.45, thenHold: false)
        case nil: glideList(to: { settledListWidth(width) }, after: 0.8, thenHold: false)
        default: break
        }
    }

    private func hingeChanged(_ pose: HingePose?) {
        let was = hinge
        hinge = pose
        guard Self.folds, pose != was else { return }
        // Leaving closed: the system is about to open the app out; the
        // width it reports from here on is no longer the outer display's.
        if !split, was == .closed || was == nil, pose != .closed, width > 0 { foldedWidth = width }
        guard split else { return }
        if pose == .flat {
            if !released { glideList(to: { settledListWidth(width) }, after: 0.15, thenHold: false) }
        } else if was == .flat {
            // Closing: the page narrows back to the outer display's width
            // while the hinge turns, before the system moves it there.
            glideList(to: { heldListWidth(width) }, thenHold: true)
        }
    }

    /// The list's highlighted row on an iPad: the page beside it. Picking
    /// a row opens that page alone, like the phone's list does.
    private var selection: Binding<String?> {
        Binding(get: { path.first }, set: { id in
            let change = { path = id.map { [$0] } ?? [] }
            if split { steady(change) } else { change() }
        })
    }

    /// The split view's visibility as shown or hidden only. On a pick the
    /// system writes `.doubleColumn` over `.all`, which mean the same with
    /// two columns, and iPadOS 27 animates that change as the sidebar
    /// shrinking and growing back. Only a real show or hide gets through.
    private var columnsShown: Binding<NavigationSplitViewVisibility> {
        Binding(get: { columns }, set: { v in
            let shown = v != .detailOnly
            // Folded, the split view is a stack and writes its own idea
            // of the columns (the page alone while it's on top): kept, it
            // opened the Duo with the list hidden and the page full-width.
            if Self.folds, !split { return }
            // Just opened, the split view may decide on its own to hide
            // the list; the half that swung in is the list's.
            if !shown, Self.folds, let t = openedAt, Date.now.timeIntervalSince(t) < 1.5 { return }
            if shown != (columns != .detailOnly) { columns = shown ? .all : .detailOnly }
        })
    }

    /// Swaps the page beside the list in place, the way Mail does: no
    /// animation for the columns to pick up and play out.
    private func steady(_ change: () -> Void) {
        var t = Transaction()
        t.disablesAnimations = true
        withTransaction(t, change)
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
        Binding(get: { path.count > 1 ? path[1] : nil }, set: { id in
            let change = { path = [AgentRoute.home] + (id.map { [$0] } ?? []) }
            if split { steady(change) } else { change() }
        })
    }

    /// Folded, the split view is a stack: the page on top while one is
    /// open, the list once it's popped.
    private var compactColumn: Binding<NavigationSplitViewColumn> {
        Binding(get: { (inAgents ? path.count > 1 : !path.isEmpty) ? .detail : .sidebar },
                set: { c in if c == .sidebar && !split { path = inAgents ? [AgentRoute.home] : [] } })
    }

    private var agentsDetailPath: Binding<[String]> {
        Binding(get: { Array(path.dropFirst(2)) }, set: { path = Array(path.prefix(2)) + $0 })
    }

    var body: some View {
        GeometryReader { geo in
            let layoutWidth = geo.size.width
            if usesSplit {
                NavigationSplitView(columnVisibility: columnsShown, preferredCompactColumn: compactColumn) {
                    Group {
                        if inAgents { agentsList } else { threadList }
                    }
                    .overlay(alignment: .trailing) {
                        // The system's divider doesn't drag by touch: this does.
                        if split {
                            ColumnResizeHandle(width: listWidth, dragging: $dragListWidth) { draggedListWidth = $0 }
                        }
                    }
                    .navigationSplitViewColumnWidth(listWidth(in: layoutWidth))
                    .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { shownListWidth = $0 }
                } detail: {
                    Group {
                        if inAgents {
                            NavigationStack(path: agentsDetailPath) {
                                Group {
                                    if path.count > 1 {
                                        page(path[1]).id(path[1])
                                    } else {
                                        ContentUnavailableView {
                                            Label {
                                                Text("No agent open")
                                            } icon: {
                                                Image("HerdrMark").resizable().scaledToFit().frame(width: 48, height: 48)
                                            }
                                        } description: {
                                            Text("Pick a chat on the left.")
                                        }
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
                    .frame(width: pageHoldWidth, alignment: .trailing)
                    .frame(maxWidth: .infinity, alignment: .trailing)
                    .background(Theme.Surface.background.ignoresSafeArea())
                    .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { detailWidth = $0 }
                }
                // The list stays beside the page, in portrait too, instead
                // of a panel over it.
                .navigationSplitViewStyle(.balanced)
            } else {
                NavigationStack(path: $path) {
                    threadList
                        .navigationDestination(for: String.self) { page($0) }
                }
            }
        }
        .tint(Theme.accent)
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: {
            width = $0
            // Only while the hinge is shut (or there is none to ask): the
            // width can grow to the inner display's a moment before the
            // size class says so.
            if !split, hinge == .closed || hinge == nil { foldedWidth = $0 }
        }
        .onChange(of: split) { was, now in sizeClassChanged(opened: !was && now) }
        .onHinge { hingeChanged($0) }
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
            if usesSplit {
                List(selection: selection) { rows }
            } else {
                List { rows }
            }
        }
        .threadsListStyle(grouped: showsGroups, sidebar: split)
        // A plain list pads every row up to 44pt and centres it, which
        // gave each title line a different gap above and below; the
        // rows here size themselves.
        .environment(\.defaultMinListRowHeight, 0)
        .scrollContentBackground(.hidden)
        // In an iPad's sidebar the system's glass panel is the background.
        .background { if !split { Theme.Surface.background.ignoresSafeArea() } }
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
        // A sidebar's bar has no room for the title beside its buttons,
        // and the road glyph alone between the groups looked stranded:
        // there the road is a badge on the computer's button instead.
        .routeTitle("Alma", menuShown: false, inHeading: split) { EmptyView() }
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if narrowBar {
                // Settings, the computer and hiding the list share one
                // menu, the sidebar button steps out (below), so the Agents
                // and new-chat buttons keep their place in the bar: at 260
                // points there is room for three things, not four.
                ToolbarItem(placement: .topBarLeading) {
                    Menu {
                        Button { showSettings = true } label: { Label("Settings", systemImage: "gearshape") }
                        Button {
                            Haptics.selection()
                            desktop = ScreenLiveModel(app: app)
                        } label: {
                            Label("Control Computer", systemImage: "display")
                        }
                        .disabled(!app.status.isOnline)
                        Button {
                            withAnimation { columns = .detailOnly }
                        } label: {
                            Label("Hide Sidebar", systemImage: "sidebar.left")
                        }
                    } label: {
                        Image(systemName: "gearshape")
                    }
                    .accessibilityLabel("Settings")
                }
            } else {
                ToolbarItem(placement: .topBarLeading) {
                    Button { showSettings = true } label: { Image(systemName: "gearshape") }
                }
                ToolbarItem(placement: .topBarLeading) {
                    Button {
                        Haptics.selection()
                        desktop = ScreenLiveModel(app: app)
                    } label: {
                        Image(systemName: "display").modifier(RouteBadge())
                    }
                    .accessibilityLabel("Control Computer")
                    .disabled(!app.status.isOnline)
                }
            }
            if app.agents?.available == true {
                ToolbarItem(placement: .topBarTrailing) {
                    Button { path = [AgentRoute.home] } label: {
                        // The herdr ram (herdr.dev logo), cut to a circle.
                        Image("HerdrMark")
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
        // The toggle steps out only while the list is on show, its place
        // taken by the gear menu's Hide Sidebar. Hidden, the list's menu
        // is gone with it, and the toggle is the only way back.
        .toolbar(removing: narrowBar && columns != .detailOnly ? .sidebarToggle : nil)
        .topBand {
            // Chrome above the list: the layout switch, and while
            // refreshing, the spinner in the room it opens up. Pulling
            // moves the list underneath, not this.
            VStack(spacing: 0) {
                if app.threadsLoaded && !app.threads.isEmpty {
                    Picker("Layout", selection: $layout) {
                        ForEach(ThreadsLayout.allCases, id: \.self) { Text($0.label).tag($0) }
                    }
                    .pickerStyle(.segmented)
                    // Beside a page the band is see-through: the switch is
                    // glass of its own, like the search field over it.
                    .padding(split ? 3 : 0)
                    .floatingChrome(Capsule(), when: split)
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
            .background(split ? .clear : Theme.Surface.background, ignoresSafeAreaEdges: [])
            .onGeometryChange(for: CGFloat.self) { $0.frame(in: .global).maxY } action: { listTop = $0 }
        }
        .sheet(isPresented: $showSettings) { SettingsView() }
        .pageSheet(item: $desktop) { desktop in
            ComputerSheet(live: desktop) { self.desktop = nil }
        }
        .sheet(isPresented: $reordering) { ProjectOrderView() }
        .renameThreadSheet($rename)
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
            // Each group is its own card: a title row, and while open, its
            // chats inside the same card. Collapsed, the page reads as a
            // short list of places, not as a few headlines floating over
            // an empty screen.
            if !pinned.isEmpty {
                Section {
                    GroupHeader(title: "Pinned", symbol: "star.fill", tint: .orange, count: nil, collapsed: nil)
                        .pullProbe(true) { pulled(to: $0) }
                        .listRowInsets(Self.rowInsets)
                        .listRowBackground(Theme.Surface.card)
                    ForEach(pinned) { t in row(t, showProject: true, inCard: true) }
                }
            }
            ForEach(Array(groups.enumerated()), id: \.element.id) { i, g in
                let isCollapsed = isFolded(g)
                Section {
                    Button { setCollapsed(g.id, !isCollapsed) } label: {
                        GroupHeader(title: g.title, symbol: g.isProject ? "folder.fill" : "tray.fill",
                                    tint: g.isProject ? Theme.accent : Theme.Text.secondary,
                                    count: g.threads.count, collapsed: isCollapsed)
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
                    .listRowBackground(Theme.Surface.card)
                    if !isCollapsed {
                        ForEach(g.threads) { t in row(t, showProject: false, inCard: true) }
                    }
                }
            }
        } else {
            ForEach(filtered) { t in row(t, showProject: true, probe: t.id == filtered.first?.id) }
        }
    }
}

extension ThreadsView {
    /// A group card's title row.
    fileprivate static let rowInsets = EdgeInsets(top: 0, leading: Theme.Spacing.gutter, bottom: 0, trailing: Theme.Spacing.gutter)
    /// Chat rows: a touch tighter than the system cell, so a title line
    /// sits close over its first chat instead of floating between groups.
    fileprivate static let chatInsets = EdgeInsets(top: 9, leading: Theme.Spacing.gutter, bottom: 9, trailing: Theme.Spacing.gutter)

    /// Chats inside a group card start under the group's title, past its
    /// glyph, so the card reads as one place with its chats in it.
    fileprivate static let cardChatInsets = EdgeInsets(top: 9, leading: Theme.Spacing.gutter + GroupHeader.iconColumn + GroupHeader.iconSpacing,
                                                        bottom: 9, trailing: Theme.Spacing.gutter)

    /// On an iPad a plain row that the list selects by its tag. A
    /// NavigationLink there is a navigation too, and iPadOS answers every
    /// tap on one with the split view's column transition: the whole
    /// sidebar shrinks and grows back.
    @ViewBuilder
    private func rowLink<Label: View>(_ id: String, @ViewBuilder label: () -> Label) -> some View {
        if usesSplit {
            label()
                .frame(maxWidth: .infinity, alignment: .leading)
                .contentShape(Rectangle())
                .tag(id)
        } else {
            NavigationLink(value: id, label: label)
        }
    }

    /// `inCard`: the row sits in a group card (Projects layout) rather than
    /// on the page.
    @ViewBuilder
    fileprivate func row(_ t: ChatThread, showProject: Bool, probe: Bool = false, inCard: Bool = false) -> some View {
        rowLink(t.id) {
            ThreadRow(thread: t, project: showProject ? app.workspace(for: t)?.displayName : nil, favoritePending: app.pendingFavorites[t.id])
                .pullProbe(probe) { pulled(to: $0) }
        }
        .listRowInsets(inCard ? Self.cardChatInsets : Self.chatInsets)
        // The page's first row meets the chrome above it with whitespace,
        // not a hairline.
        .listRowSeparator(probe ? .hidden : .automatic, edges: .top)
        .contextMenu {
            Button { rename.begin(t.id, title: t.title) } label: { Label("Rename", systemImage: "pencil") }
                .disabled(!app.status.isOnline)
            Button { copyReference(t) } label: { Label("Copy Reference", systemImage: "at") }
            Button { Task { await app.toggleFavorite(t) } } label: {
                Label(app.isFavorited(t) ? "Unfavorite" : "Favorite", systemImage: app.isFavorited(t) ? "star.slash" : "star")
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
            } label: { Label(app.isFavorited(t) ? "Unfavorite" : "Favorite", systemImage: app.isFavorited(t) ? "star.slash" : "star") }
            .tint(.orange)
        }
        // In an iPad's sidebar the system draws the picked row's highlight.
        .listRowBackground(inCard ? AnyView(Theme.Surface.card) : split ? nil : AnyView(Color.clear))
    }
}

private extension View {
    /// The hinge turning: whether it's flat, nil when there is none.
    @ViewBuilder
    func onHinge(_ action: @escaping (HingePose?) -> Void) -> some View {
        if #available(iOS 27.1, *) {
            onHingeChange { _, new in
                action(new.hinge.flatMap { hinge -> HingePose? in
                    switch hinge.status {
                    case .closed: .closed
                    case .partiallyOpen: .partial
                    case .fullyOpen: .flat
                    default: nil
                    }
                })
            }
        } else {
            self
        }
    }

    /// Reports where this row sits on screen, for pull detection. Only
    /// the first row probes; the rest resolve to a constant. Global
    /// coordinates, because the chrome above the list is measured in the
    /// same space and a named space does not reach into a safe-area inset.
    func pullProbe(_ enabled: Bool, _ report: @escaping (CGFloat) -> Void) -> some View {
        onGeometryChange(for: CGFloat.self) { enabled ? $0.frame(in: .global).minY : 0 } action: { if enabled { report($0) } }
    }

    /// Recents is one plain list on the page; Projects is a stack of
    /// cards. Switching the layout swaps the list.
    @ViewBuilder
    func threadsListStyle(grouped: Bool, sidebar: Bool) -> some View {
        if sidebar && !grouped {
            listStyle(.sidebar)
        } else if grouped {
            listStyle(.insetGrouped).listSectionSpacing(GroupHeader.cardGap)
                // The grouped style's own top inset would leave a header's
                // worth of empty band under the layout switch.
                .contentMargins(.top, 6, for: .scrollContent)
        } else {
            listStyle(.plain).listSectionSpacing(0)
        }
    }
}

/// A group card's title row: a glyph, the name, how many chats it holds,
/// and a disclosure.
struct GroupHeader: View {
    let title: String
    let symbol: String
    var tint: Color = Theme.accent
    let count: Int?
    /// nil = not collapsible.
    let collapsed: Bool?

    static let iconColumn: CGFloat = 24
    static let iconSpacing: CGFloat = 12
    /// Between one card and the next.
    static let cardGap: CGFloat = 12

    var body: some View {
        HStack(spacing: GroupHeader.iconSpacing) {
            Image(systemName: symbol)
                .font(.body)
                .foregroundStyle(tint)
                .frame(width: GroupHeader.iconColumn)
            Text(title)
                .font(.body.weight(.semibold))
                .foregroundStyle(Theme.Text.primary)
                .lineLimit(1)
            Spacer(minLength: 8)
            HStack(spacing: 6) {
                if let count {
                    Text(count, format: .number)
                        .font(.subheadline.monospacedDigit())
                        .foregroundStyle(Theme.Text.secondary)
                }
                if let collapsed {
                    Image(systemName: "chevron.right")
                        .font(.footnote.weight(.semibold))
                        .foregroundStyle(Theme.Text.tertiary)
                        .rotationEffect(.degrees(collapsed ? 0 : 90))
                        .frame(width: 14)
                }
            }
        }
        .padding(.vertical, 12)
        .contentShape(Rectangle())
        .textCase(nil)
    }
}

struct ThreadRow: View {
    let thread: ChatThread
    var project: String? = nil
    /// A favorite change the Mac hasn't confirmed: the state asked for.
    var favoritePending: Bool? = nil

    var body: some View {
        HStack(spacing: 12) {
            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 6) {
                    // Outlined while the change is on its way, filled once the Mac has it.
                    if favoritePending != nil {
                        Image(systemName: "star").font(.caption2).foregroundStyle(.orange)
                    } else if thread.isFavorited {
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

/// A grip on the list column's trailing edge: drag it to make the list
/// wider or narrower, double-tap it for the standard width again. The
/// width lands in `commit` when the finger lifts (0 for the standard one).
private struct ColumnResizeHandle: View {
    let width: CGFloat
    @Binding var dragging: CGFloat?
    let commit: (Double) -> Void
    @State private var start: CGFloat?

    var body: some View {
        Color.clear
            .frame(width: 14)
            .frame(maxHeight: .infinity)
            .contentShape(Rectangle())
            .overlay(alignment: .trailing) {
                Capsule()
                    .fill(Theme.Text.secondary.opacity(dragging == nil ? 0.25 : 0.7))
                    .frame(width: dragging == nil ? 3 : 4, height: dragging == nil ? 32 : 44)
                    .padding(.trailing, 3)
                    .animation(Motion.snappy, value: dragging == nil)
            }
            .gesture(
                DragGesture(minimumDistance: 2, coordinateSpace: .global)
                    .onChanged { g in
                        if start == nil {
                            start = width
                            Haptics.selection()
                        }
                        dragging = (start ?? width) + g.translation.width
                    }
                    .onEnded { _ in
                        commit(Double(width))
                        dragging = nil
                        start = nil
                    }
            )
            .onTapGesture(count: 2) {
                Haptics.selection()
                withAnimation(Motion.snappy) { commit(0) }
            }
            .accessibilityLabel("Resize list")
            .accessibilityHint("Drag sideways to resize; double-tap for the standard width.")
    }
}

private enum HingePose { case closed, partial, flat }
