// How threads fall into projects. Mirrors the desktop ProjectSidebar.

package me.yetone.alma.threads

import me.yetone.alma.chat.ChatThread
import me.yetone.alma.chat.Workspace

object ThreadGrouping {
    const val UNCATEGORIZED = "__uncategorized__"

    data class Group(val id: String, val workspace: Workspace?, val threads: List<ChatThread>) {
        val title: String get() = workspace?.displayName ?: "No project"
        val isProject: Boolean get() = workspace != null
    }

    fun rootId(id: String, map: Map<String, Workspace>): String {
        var current = id
        val seen = HashSet<String>()
        while (true) {
            val parent = map[current]?.parentWorkspaceId ?: break
            if (!seen.add(current)) break
            current = parent
        }
        return current
    }

    fun project(thread: ChatThread, workspaces: List<Workspace>): Workspace? {
        val wid = thread.workspaceId ?: return null
        val map = workspaces.associateBy { it.id }
        if (map[wid] == null) return null
        return map[rootId(wid, map)]
    }

    fun <T> ordered(items: List<T>, order: List<String>, id: (T) -> String, name: (T) -> String): List<T> {
        val rank = HashMap<String, Int>()
        order.forEachIndexed { i, s -> rank.putIfAbsent(s, i) }
        return items.sortedWith { a, b ->
            val x = rank[id(a)]
            val y = rank[id(b)]
            when {
                x != null && y != null -> x.compareTo(y)
                x != null -> -1
                y != null -> 1
                else -> String.CASE_INSENSITIVE_ORDER.compare(name(a), name(b))
            }
        }
    }

    /**
     * A project's threads: favorited ones first, then the rest, each part
     * newest first. A star pins a thread within its own project, as the
     * desktop sidebar does (src/lib/projectThreadOrder.ts).
     */
    fun projectOrdered(threads: List<ChatThread>, isFavorited: (ChatThread) -> Boolean = { it.isFavorited }): List<ChatThread> =
        threads.sortedWith(compareByDescending<ChatThread> { isFavorited(it) }.thenByDescending { it.updatedAt })

    /**
     * Non-empty groups, projects in `order` (then A→Z by name), "No project"
     * last. Threads inside a project are favorites first, then newest first;
     * "No project" is newest first.
     */
    fun groups(
        threads: List<ChatThread>, workspaces: List<Workspace>, order: List<String> = emptyList(),
        isFavorited: (ChatThread) -> Boolean = { it.isFavorited },
    ): List<Group> {
        val map = workspaces.associateBy { it.id }
        val buckets = LinkedHashMap<String, MutableList<ChatThread>>()
        for (t in threads) {
            val wid = t.workspaceId
            val key = if (wid != null && map[wid] != null) rootId(wid, map) else UNCATEGORIZED
            buckets.getOrPut(key) { mutableListOf() }.add(t)
        }
        var out = buckets.filterKeys { it != UNCATEGORIZED }.map { (k, ts) ->
            Group(k, map[k], projectOrdered(ts, isFavorited))
        }
        out = ordered(out, order, { it.id }, { it.workspace?.name ?: "" })
        val rest = buckets[UNCATEGORIZED]
        if (!rest.isNullOrEmpty()) out = out + Group(UNCATEGORIZED, null, rest.sortedByDescending { it.updatedAt })
        return out
    }

    fun pinned(threads: List<ChatThread>): List<ChatThread> =
        threads.filter { (it.sidebarPinSlot ?: 0) in 1..3 }.sortedBy { it.sidebarPinSlot ?: 0 }
}
