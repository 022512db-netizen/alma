// How threads fall into projects. Mirrors the desktop ProjectSidebar.

package me.yetone.alma.threads

import me.yetone.alma.chat.ChatThread
import me.yetone.alma.chat.ThreadLabel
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

    // The last list's id map: every row asks for its project on each
    // render, and building the map per row made a long list slow.
    @Volatile private var mapCache: Pair<List<Workspace>, Map<String, Workspace>>? = null

    private fun byId(workspaces: List<Workspace>): Map<String, Workspace> {
        mapCache?.let { (of, map) -> if (of === workspaces) return map }
        return workspaces.associateBy { it.id }.also { mapCache = workspaces to it }
    }

    fun project(thread: ChatThread, workspaces: List<Workspace>): Workspace? {
        val wid = thread.workspaceId ?: return null
        val map = byId(workspaces)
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
     * A project's chats in the order they were dragged to on the computer
     * (desktop z9_threadorder.go; Discord: zyd147_79408): chats the order
     * doesn't know (newer ones) lead in their usual order, the rest follow
     * in the dragged order.
     */
    fun dragOrdered(threads: List<ChatThread>, order: List<String>?): List<ChatThread> {
        if (order.isNullOrEmpty() || threads.size < 2) return threads
        val rank = HashMap<String, Int>()
        order.forEachIndexed { i, id -> rank.putIfAbsent(id, i) }
        val (known, fresh) = threads.partition { rank.containsKey(it.id) }
        return fresh + known.sortedBy { rank.getValue(it.id) }
    }

    /**
     * Non-empty groups, projects in `order` (then A→Z by name), "No project"
     * last. Threads inside a project are favorites first, then newest first;
     * "No project" is newest first.
     */
    fun groups(
        threads: List<ChatThread>, workspaces: List<Workspace>, order: List<String> = emptyList(),
        threadOrder: Map<String, List<String>> = emptyMap(),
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
            Group(k, map[k], dragOrdered(projectOrdered(ts, isFavorited), threadOrder[k]))
        }
        out = ordered(out, order, { it.id }, { it.workspace?.name ?: "" })
        val rest = buckets[UNCATEGORIZED]
        if (!rest.isNullOrEmpty()) out = out + Group(UNCATEGORIZED, null, rest.sortedByDescending { it.updatedAt })
        return out
    }

    /** A group shows this many chats until "Show all" is tapped, as the
     *  desktop sidebar does (PROJECT_RECENT_THREAD_LIMIT in ProjectSidebar). */
    const val RECENT_LIMIT = 5

    /** How long a card shown in full stays so while a chat covers the
     *  list: back within it, the card is still open where you left it
     *  (Discord: Been); away longer, it folds back to the recent five. */
    const val REVEAL_HOLD_MS = 60_000L

    fun keepsRevealed(coveredAt: Long?, now: Long = System.currentTimeMillis()): Boolean =
        coveredAt == null || now - coveredAt <= REVEAL_HOLD_MS

    /** The chats a group card lists, and how many "Show all" would add.
     *  Folded, the first [RECENT_LIMIT] show, plus the open chat when it sits
     *  further down, so the page beside the list keeps its row. `hidden` is
     *  null when the group is too short to fold at all. */
    fun folded(threads: List<ChatThread>, revealed: Boolean, openId: String?, limit: Int = RECENT_LIMIT): Pair<List<ChatThread>, Int?> {
        if (threads.size <= limit) return threads to null
        if (revealed) return threads to threads.size - limit
        val shown = threads.take(limit).toMutableList()
        val i = if (openId == null) -1 else threads.indexOfFirst { it.id == openId }
        if (i >= limit) shown.add(threads[i])
        return shown to threads.size - shown.size
    }

    /** The desktop GTD sidebar's statuses, in its order (sidebar_gtd.go). */
    data class GtdStatus(val id: String, val title: String, val symbol: String)
    val GTD_STATUSES = listOf(
        GtdStatus("inbox", "Inbox", "tray"),
        GtdStatus("todo", "To Do", "list.bullet"),
        GtdStatus("in_progress", "In Progress", "clock"),
        GtdStatus("done", "Done", "checkmark.circle"),
        GtdStatus("archived", "Archived", "archivebox"),
    )
    /** A GTD section lists this many before "Show all", as the desktop's. */
    const val GTD_LIMIT = 20

    sealed interface GtdKind {
        data object Favorites : GtdKind
        data object Status : GtdKind
        data class Label(val color: String) : GtdKind
    }
    data class GtdSection(val id: String, val kind: GtdKind, val title: String, val symbol: String, val threads: List<ChatThread>)

    /** The GTD layout, as the desktop's GTD sidebar builds it (sbGtdBuild):
     *  Favorites (pinned ones by their order, then the rest newest first),
     *  each status that holds a chat (unset is Inbox), then every label in
     *  its order, empty or not. Chats in a section are newest first. */
    fun gtdSections(
        threads: List<ChatThread>, labels: List<ThreadLabel>,
        isFavorited: (ChatThread) -> Boolean = { it.isFavorited },
    ): List<GtdSection> {
        val newest = threads.sortedByDescending { it.updatedAt }
        val out = mutableListOf<GtdSection>()
        val favs = newest.filter(isFavorited)
        if (favs.isNotEmpty()) {
            val pinnedFavs = favs.filter { it.isFavoritePinned }.sortedByDescending { it.favoritePinnedOrder }
            out += GtdSection("favorites", GtdKind.Favorites, "Favorites", "star.fill", pinnedFavs + favs.filter { !it.isFavoritePinned })
        }
        for (s in GTD_STATUSES) {
            val list = newest.filter { it.gtdStatus == s.id }
            if (list.isNotEmpty()) out += GtdSection("status-${s.id}", GtdKind.Status, s.title, s.symbol, list)
        }
        for (l in labels.sortedBy { it.sortOrder }) {
            out += GtdSection("label-${l.id}", GtdKind.Label(l.color), l.name.ifEmpty { "Label" }, "tag.fill", newest.filter { l.id in it.labelIds })
        }
        return out
    }

    fun pinned(threads: List<ChatThread>): List<ChatThread> =
        threads.filter { (it.sidebarPinSlot ?: 0) in 1..3 }.sortedBy { it.sidebarPinSlot ?: 0 }
}

/**
 * A project's chats filtered from its menu, as the desktop's project menu
 * does (sb_filter.go) and iOS (ProjectChatFilter): the chats never renamed
 * by hand, those waiting on the person (a permission or a question), those
 * with a reply not yet read. Ticked together they narrow. Kept per phone,
 * by project id, in the desktop's bits (Discord: Been).
 */
object ProjectChatFilter {
    const val UNRENAMED = 1
    const val WAITING = 2
    const val UNREAD = 4
    const val KEY = "alma.projectChatFilters"

    fun decode(raw: String?): Map<String, Int> {
        val obj = raw?.let { me.yetone.alma.support.JsonValue.parse(it) }?.obj ?: return emptyMap()
        return buildMap { for ((k, v) in obj) { val f = v.int ?: 0; if (f != 0) put(k, f) } }
    }

    fun encode(m: Map<String, Int>): String? {
        val plain = m.filterValues { it != 0 }
        if (plain.isEmpty()) return null
        return me.yetone.alma.support.JsonValue.wrap(plain).text
    }

    /** Whether a chat passes every filter in [f]. */
    fun matches(f: Int, t: ChatThread, waiting: Boolean, unread: Boolean): Boolean {
        if (f and UNRENAMED != 0 && t.titleByUser) return false
        if (f and WAITING != 0 && !waiting) return false
        if (f and UNREAD != 0 && !unread) return false
        return true
    }
}
