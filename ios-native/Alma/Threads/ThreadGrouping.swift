// How threads fall into projects. Mirrors the desktop ProjectSidebar:
// a thread belongs to the root of its workspace (worktrees fold into the
// project they were cut from), unknown or session workspaces mean "no
// project", and that group always comes last.

import Foundation

enum ThreadGrouping {
    static let uncategorized = "__uncategorized__"

    struct Group: Identifiable, Equatable {
        let id: String
        let workspace: Workspace?
        var threads: [ChatThread]

        var title: String { workspace?.displayName ?? "No project" }
        var isProject: Bool { workspace != nil }
    }

    /// Follow parent links up to the root, guarding against cycles.
    static func rootId(of id: String, in map: [String: Workspace]) -> String {
        var current = id
        var seen: Set<String> = []
        while let ws = map[current], let parent = ws.parentWorkspaceId, seen.insert(current).inserted {
            current = parent
        }
        return current
    }

    /// The project a thread shows under, or nil for the "No project" group.
    static func project(for thread: ChatThread, in workspaces: [Workspace]) -> Workspace? {
        guard let wid = thread.workspaceId else { return nil }
        let map = Dictionary(workspaces.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
        guard map[wid] != nil else { return nil }
        return map[rootId(of: wid, in: map)]
    }

    /// Non-empty groups, projects A→Z by name, "No project" last. Threads
    /// inside a group are newest first.
    static func groups(threads: [ChatThread], workspaces: [Workspace]) -> [Group] {
        let map = Dictionary(workspaces.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
        var buckets: [String: [ChatThread]] = [:]
        for t in threads {
            let key: String
            if let wid = t.workspaceId, map[wid] != nil { key = rootId(of: wid, in: map) } else { key = uncategorized }
            buckets[key, default: []].append(t)
        }
        var out: [Group] = []
        for (key, ts) in buckets where key != uncategorized {
            out.append(Group(id: key, workspace: map[key], threads: ts.sorted { $0.updatedAt > $1.updatedAt }))
        }
        out.sort { ($0.workspace?.name ?? "").localizedCaseInsensitiveCompare($1.workspace?.name ?? "") == .orderedAscending }
        if let rest = buckets[uncategorized], !rest.isEmpty {
            out.append(Group(id: uncategorized, workspace: nil, threads: rest.sorted { $0.updatedAt > $1.updatedAt }))
        }
        return out
    }

    /// Desktop sidebar pins (slots 1…3), in slot order.
    static func pinned(_ threads: [ChatThread]) -> [ChatThread] {
        threads.filter { ($0.sidebarPinSlot ?? 0) >= 1 && ($0.sidebarPinSlot ?? 0) <= 3 }
            .sorted { ($0.sidebarPinSlot ?? 0) < ($1.sidebarPinSlot ?? 0) }
    }
}
