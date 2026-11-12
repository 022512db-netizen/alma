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

        var title: String { workspace?.displayName ?? String(localized: "No project") }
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

    /// Projects in `order` first, in that order; the rest A→Z by name after
    /// them, as the desktop sidebar ranks them.
    static func ordered<T>(_ items: [T], order: [String], id: (T) -> String, name: (T) -> String) -> [T] {
        let rank = Dictionary(order.enumerated().map { ($1, $0) }, uniquingKeysWith: { a, _ in a })
        return items.sorted { a, b in
            switch (rank[id(a)], rank[id(b)]) {
            case let (x?, y?): return x < y
            case (.some, nil): return true
            case (nil, .some): return false
            case (nil, nil): return name(a).localizedCaseInsensitiveCompare(name(b)) == .orderedAscending
            }
        }
    }

    /// A project's threads: favorited ones first, then the rest, each part
    /// newest first. A star pins a thread within its own project, as the
    /// desktop sidebar does (src/lib/projectThreadOrder.ts).
    static func projectOrdered(_ threads: [ChatThread], isFavorited: (ChatThread) -> Bool = { $0.isFavorited }) -> [ChatThread] {
        threads.sorted { a, b in
            let fa = isFavorited(a), fb = isFavorited(b)
            if fa != fb { return fa }
            return a.updatedAt > b.updatedAt
        }
    }

    /// Non-empty groups, projects in `order` (then A→Z by name), "No
    /// project" last. Threads inside a project are favorites first, then
    /// newest first; "No project" is newest first.
    static func groups(threads: [ChatThread], workspaces: [Workspace], order: [String] = [],
                       isFavorited: (ChatThread) -> Bool = { $0.isFavorited }) -> [Group] {
        let map = Dictionary(workspaces.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
        var buckets: [String: [ChatThread]] = [:]
        for t in threads {
            let key: String
            if let wid = t.workspaceId, map[wid] != nil { key = rootId(of: wid, in: map) } else { key = uncategorized }
            buckets[key, default: []].append(t)
        }
        var out: [Group] = []
        for (key, ts) in buckets where key != uncategorized {
            out.append(Group(id: key, workspace: map[key], threads: projectOrdered(ts, isFavorited: isFavorited)))
        }
        out = ordered(out, order: order, id: \.id, name: { $0.workspace?.name ?? "" })
        if let rest = buckets[uncategorized], !rest.isEmpty {
            out.append(Group(id: uncategorized, workspace: nil, threads: rest.sorted { $0.updatedAt > $1.updatedAt }))
        }
        return out
    }

    /// A group shows this many chats until "Show all" is tapped, as the
    /// desktop sidebar does (PROJECT_RECENT_THREAD_LIMIT in ProjectSidebar).
    static let recentLimit = 5

    /// The chats a group card lists, and how many "Show all" would add.
    /// Folded, the first `recentLimit` show, plus the open chat when it sits
    /// further down, so the page beside the list keeps its row. `hidden` is
    /// nil when the group is too short to fold at all.
    static func folded(_ threads: [ChatThread], revealed: Bool, openId: String?) -> (shown: [ChatThread], hidden: Int?) {
        guard threads.count > recentLimit else { return (threads, nil) }
        if revealed { return (threads, threads.count - recentLimit) }
        var shown = Array(threads.prefix(recentLimit))
        if let openId, let i = threads.firstIndex(where: { $0.id == openId }), i >= recentLimit {
            shown.append(threads[i])
        }
        return (shown, threads.count - shown.count)
    }

    /// Desktop sidebar pins (slots 1…3), in slot order.
    static func pinned(_ threads: [ChatThread]) -> [ChatThread] {
        threads.filter { ($0.sidebarPinSlot ?? 0) >= 1 && ($0.sidebarPinSlot ?? 0) <= 3 }
            .sorted { ($0.sidebarPinSlot ?? 0) < ($1.sidebarPinSlot ?? 0) }
    }
}
