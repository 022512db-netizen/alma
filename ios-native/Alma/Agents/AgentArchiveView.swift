// Archived chats: tabs the Mac closed to free itself (a workspace over its
// tab limit, its chats idle for hours) or the user archived, kept to open
// again with the same agent session (electron/herdr/archive.ts).

import SwiftUI

/// What GET /api/herdr/archive answers.
struct HerdrArchive: Equatable {
    struct Settings: Equatable {
        var enabled: Bool
        var maxTabs: Int
        var idleHours: Double

        init?(_ j: JSONValue?) {
            guard let j, let enabled = j["enabled"]?.bool else { return nil }
            self.enabled = enabled
            maxTabs = j["max_tabs"]?.int ?? 6
            idleHours = j["idle_hours"]?.double ?? 3
        }
    }

    var settings: Settings
    /// Newest first.
    var chats: [HerdrArchivedChat]

    init?(_ j: JSONValue?) {
        guard let settings = Settings(j?["settings"]), let list = j?["chats"]?.array else { return nil }
        self.settings = settings
        chats = list.compactMap(HerdrArchivedChat.init)
    }
}

struct HerdrArchivedChat: Identifiable, Equatable {
    let id: String
    let archivedAt: Date
    /// The herdr workspace it was in, and that workspace's label.
    let workspaceID: String
    let workspace: String
    let tab: String
    let title: String
    let agent: String

    init?(_ j: JSONValue) {
        guard let id = j["id"]?.string else { return nil }
        self.id = id
        archivedAt = Date(timeIntervalSince1970: (j["archived_at"]?.double ?? 0) / 1000)
        workspaceID = j["workspace_id"]?.string ?? ""
        workspace = j["workspace"]?.string ?? ""
        tab = j["tab"]?.string ?? ""
        title = j["title"]?.string ?? ""
        agent = j["agent"]?.string ?? ""
    }

    /// What the chat was about, else its tab's label, else its agent.
    var displayTitle: String {
        if !title.isEmpty { return title }
        if !tab.isEmpty { return tab }
        return AgentKind(rawValue: agent)?.title ?? agent
    }

    /// Whether it was in `ws`: by id, or by label when herdr no longer has
    /// that id.
    func isIn(_ ws: HerdrWorkspace, of snapshot: HerdrSnapshot) -> Bool {
        if !workspaceID.isEmpty, workspaceID == ws.id { return true }
        return !workspace.isEmpty && workspace == ws.label
            && (workspaceID.isEmpty || !snapshot.workspaces.contains { $0.id == workspaceID })
    }

    /// The agents whose sessions open again, and so can be archived.
    static func canArchive(_ agent: String?) -> Bool {
        ["claude", "codex", "pi", "omp"].contains(agent ?? "")
    }
}

/// The archived chats, newest first: a tap opens one again. Below them,
/// whether idle chats are archived by themselves, and the rarer knobs
/// under Advanced.
struct ArchivedChatsView: View {
    /// Only this workspace's chats; nil is every workspace's, each under
    /// its own heading.
    var workspaceID: String? = nil
    @AppEnvironment private var app
    @State private var reopening: String?
    @State private var failure: (title: String, message: String)?
    @State private var showsAdvanced = false
    /// The tab limit while the stepper is being pressed; saved once it rests.
    @State private var maxTabsDraft: Int?

    private static let idleChoices: [Double] = [1, 2, 3, 6, 12, 24]

    var body: some View {
        let agents = app.agents
        let archive = agents?.archive
        let snapshot = agents?.snapshot ?? .empty
        let space = workspaceID.flatMap { id in snapshot.workspaces.first { $0.id == id } }
        let groups = archive.map { Self.groups($0.chats, in: space, snapshot: snapshot) } ?? []
        List {
            if archive == nil {
                Section { ProgressView().frame(maxWidth: .infinity) }
            } else if groups.isEmpty {
                Section { Text("No archived chats").foregroundStyle(.secondary) }
            }
            ForEach(groups, id: \.key) { group in
                Section {
                    ForEach(group.chats) { chat in
                        Button { reopen(chat) } label: {
                            ArchivedChatRow(chat: chat, reopening: reopening == chat.id)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .disabled(reopening != nil)
                        .swipeActions(edge: .trailing) {
                            Button("Forget", systemImage: "trash") { forget(chat) }
                                .tint(.red)
                        }
                        .swipeActions(edge: .leading) {
                            Button("Reopen", systemImage: "arrow.uturn.backward") { reopen(chat) }
                                .tint(.blue)
                        }
                        .contextMenu {
                            Button("Reopen", systemImage: "arrow.uturn.backward") { reopen(chat) }
                            Button("Forget", systemImage: "trash", role: .destructive) { forget(chat) }
                        }
                    }
                } header: {
                    if space == nil { Text(group.label) }
                }
            }
            if let settings = archive?.settings {
                Section {
                    Toggle("Archive idle chats automatically", isOn: Binding(get: { settings.enabled }, set: { on in
                        save { try await $0.setArchiveSettings(enabled: on) }
                    }))
                    .tint(Theme.accent)
                    DisclosureGroup("Advanced", isExpanded: $showsAdvanced) {
                        let maxTabs = maxTabsDraft ?? settings.maxTabs
                        Stepper(value: Binding(get: { maxTabs }, set: { maxTabsDraft = $0 }), in: 1...30) {
                            LabeledContent("Tabs per workspace", value: "\(maxTabs)")
                        }
                        Picker("Idle for", selection: Binding(get: { settings.idleHours }, set: { hours in
                            save { try await $0.setArchiveSettings(idleHours: hours) }
                        })) {
                            ForEach(Self.choices(settings.idleHours), id: \.self) { hours in
                                Text(Self.hours(hours)).tag(hours)
                            }
                        }
                    }
                }
            }
        }
        .listStyle(.insetGrouped)
        .scrollContentBackground(.hidden)
        .background(Theme.Surface.background.ignoresSafeArea())
        .animation(Motion.snappy, value: archive)
        .navigationTitle(space?.label ?? String(localized: "Archived"))
        .navigationBarTitleDisplayMode(.inline)
        .task { await agents?.loadArchive() }
        .refreshable { await agents?.loadArchive() }
        .onAppear { agents?.archiveShown += 1 }
        .onDisappear { agents?.archiveShown -= 1 }
        // The tab limit goes to the Mac once the stepper rests: each step
        // would archive chats on the way down.
        .task(id: maxTabsDraft) {
            guard let draft = maxTabsDraft else { return }
            try? await Task.sleep(for: .milliseconds(700))
            guard !Task.isCancelled else { return }
            save { try await $0.setArchiveSettings(maxTabs: draft) }
            maxTabsDraft = nil
        }
        .alert(failure?.title ?? "", isPresented: Binding(get: { failure != nil }, set: { if !$0 { failure = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(failure?.message ?? "")
        }
    }

    struct Group {
        var key: String
        var label: String
        var chats: [HerdrArchivedChat]
    }

    /// The list as it shows: only `space`'s chats when it is set, else every
    /// chat under its workspace, in the Mac's workspace order (workspaces
    /// herdr no longer has last), newest first within each.
    static func groups(_ chats: [HerdrArchivedChat], in space: HerdrWorkspace?, snapshot: HerdrSnapshot) -> [Group] {
        if let space {
            let mine = chats.filter { $0.isIn(space, of: snapshot) }
            return mine.isEmpty ? [] : [Group(key: "id:" + space.id, label: space.label, chats: mine)]
        }
        var out = snapshot.workspaces.map { Group(key: "id:" + $0.id, label: $0.label, chats: []) }
        var at = Dictionary(uniqueKeysWithValues: out.enumerated().map { ($1.key, $0) })
        for chat in chats {
            var key = "id:" + chat.workspaceID
            if chat.workspaceID.isEmpty || at[key] == nil { key = "label:" + chat.workspace }
            if at[key] == nil {
                at[key] = out.count
                out.append(Group(key: key, label: chat.workspace.isEmpty ? String(localized: "Other") : chat.workspace, chats: []))
            }
            out[at[key]!].chats.append(chat)
        }
        // The Mac's workspaces in its order, then the ones it no longer has by name.
        let known = snapshot.workspaces.count
        let gone = out[known...].sorted { $0.label.localizedStandardCompare($1.label) == .orderedAscending }
        return (Array(out[..<known]) + gone).filter { !$0.chats.isEmpty }
    }

    private func reopen(_ chat: HerdrArchivedChat) {
        guard let agents = app.agents, reopening == nil else { return }
        Haptics.selection()
        reopening = chat.id
        Task {
            do {
                let pane = try await agents.reopen(chat)
                reopening = nil
                if let pane { app.requestedThreadId = AgentRoute.pane(pane) }
            } catch {
                reopening = nil
                Haptics.notify(.error)
                failure = (String(localized: "Couldn't open the chat again"), error.localizedDescription)
            }
        }
    }

    private func forget(_ chat: HerdrArchivedChat) {
        guard let agents = app.agents else { return }
        Haptics.selection()
        Task {
            do { try await agents.forget(chat) } catch {
                Haptics.notify(.error)
                failure = (String(localized: "Couldn't forget the chat"), error.localizedDescription)
            }
        }
    }

    private func save(_ change: @escaping (AgentsModel) async throws -> Void) {
        guard let agents = app.agents else { return }
        Task {
            do { try await change(agents) } catch {
                Haptics.notify(.error)
                failure = (String(localized: "Couldn't change the setting"), error.localizedDescription)
            }
        }
    }

    /// The usual choices, and the Mac's own if it is another.
    private static func choices(_ current: Double) -> [Double] {
        idleChoices.contains(current) ? idleChoices : (idleChoices + [current]).sorted()
    }

    private static func hours(_ h: Double) -> String {
        Duration.seconds(h * 3600).formatted(.units(allowed: [.hours, .minutes], width: .wide))
    }
}

private struct ArchivedChatRow: View {
    let chat: HerdrArchivedChat
    let reopening: Bool

    var body: some View {
        HStack(spacing: 12) {
            VStack(alignment: .leading, spacing: 2) {
                Text(chat.displayTitle)
                    .foregroundStyle(Theme.Text.primary)
                    .lineLimit(1)
                HStack(spacing: 4) {
                    AgentGlyph(agent: chat.agent)
                    // The workspace is the section's heading, or the page's.
                    Text(chat.archivedAt.formatted(.relative(presentation: .named)))
                        .lineLimit(1)
                }
                .font(.footnote)
                .foregroundStyle(.secondary)
            }
            Spacer(minLength: 0)
            if reopening {
                ProgressView().controlSize(.small)
            }
        }
    }
}
