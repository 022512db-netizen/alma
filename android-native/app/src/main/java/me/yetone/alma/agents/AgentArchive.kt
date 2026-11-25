// Archived chats: idle herdr tabs the computer closed to free memory (or the
// user archived by hand), kept so the same agent session opens again later.
// GET/PUT/POST/DELETE /api/herdr/archive…; the count rides /ws/herdr.

package me.yetone.alma.agents

import me.yetone.alma.support.JsonValue

/** When the computer archives idle chats by itself. */
data class ArchiveSettings(
    val enabled: Boolean = true,
    /** Tabs a workspace keeps before its idle ones are archived. */
    val maxTabs: Int = 6,
    /** How long a chat sits unused before it may be archived. */
    val idleHours: Double = 3.0,
) {
    /** The idle times offered, with the one set on the computer when it
     *  is none of them. */
    val idleChoices: List<Double>
        get() = if (IDLE_CHOICES.any { it == idleHours }) IDLE_CHOICES else (IDLE_CHOICES + idleHours).sorted()

    companion object {
        val TAB_RANGE = 1..30
        val IDLE_CHOICES = listOf(1.0, 2.0, 3.0, 6.0, 12.0, 24.0)

        fun from(j: JsonValue?): ArchiveSettings? {
            val o = j?.obj ?: return null
            val d = ArchiveSettings()
            return ArchiveSettings(
                enabled = o["enabled"]?.bool ?: d.enabled,
                maxTabs = o["max_tabs"]?.int ?: d.maxTabs,
                idleHours = o["idle_hours"]?.double ?: d.idleHours,
            )
        }

        /** "1 hour", "3 hours", "1.5 hours". */
        fun idleLabel(hours: Double): String {
            if (hours == 1.0) return "1 hour"
            val n = if (hours == Math.floor(hours)) hours.toLong().toString() else hours.toString()
            return "$n hours"
        }
    }
}

data class ArchivedChat(
    val id: String,
    /** ms since the epoch. */
    val archivedAt: Long,
    /** "auto" or "manual". */
    val reason: String,
    val workspaceID: String,
    /** The workspace's label when it was archived. */
    val workspace: String,
    val folder: String?,
    /** The tab's own label, when it had one. */
    val tab: String,
    /** What the chat was about: its latest turn, else the terminal title. */
    val title: String,
    val agent: String,
    val session: String,
    val cwd: String?,
    val args: List<String>,
    val lastActiveAt: Long?,
) {
    /** The title, else the tab's name (not herdr's bare number), else the agent. */
    val displayName: String
        get() {
            title.trim().takeIf { it.isNotEmpty() }?.let { return it }
            val t = tab.trim()
            if (t.isNotEmpty() && !GENERIC_TAB.matches(t)) return t
            return AgentKind.entries.firstOrNull { it.raw == agent }?.title ?: agent
        }

    /** Whether it was in `ws`: by id, or by label when herdr no longer has
     *  that id. */
    fun isIn(ws: HerdrWorkspace, snapshot: HerdrSnapshot): Boolean {
        if (workspaceID.isNotEmpty() && workspaceID == ws.id) return true
        return workspace.isNotEmpty() && workspace == ws.label &&
            (workspaceID.isEmpty() || snapshot.workspaces.none { it.id == workspaceID })
    }

    companion object {
        private val GENERIC_TAB = Regex("(?i)^(\\d+|tab \\d+)$")

        fun from(j: JsonValue?): ArchivedChat? {
            val o = j?.obj ?: return null
            val id = o["id"]?.string?.takeIf { it.isNotEmpty() } ?: return null
            return ArchivedChat(
                id = id,
                archivedAt = o["archived_at"]?.long ?: 0L,
                reason = o["reason"]?.string ?: "auto",
                workspaceID = o["workspace_id"]?.string ?: "",
                workspace = o["workspace"]?.string ?: "",
                folder = o["folder"]?.string,
                tab = o["tab"]?.string ?: "",
                title = o["title"]?.string ?: "",
                agent = o["agent"]?.string ?: "",
                session = o["session"]?.string ?: "",
                cwd = o["cwd"]?.string,
                args = o["args"]?.array?.mapNotNull { it.string }.orEmpty(),
                lastActiveAt = o["last_active_at"]?.long,
            )
        }
    }
}

/** What GET /api/herdr/archive answers: the settings and the chats, newest first. */
data class HerdrArchive(val settings: ArchiveSettings, val chats: List<ArchivedChat>) {
    companion object {
        /** null when the answer isn't the archive (an older Alma's web app). */
        fun from(j: JsonValue?): HerdrArchive? {
            val settings = ArchiveSettings.from(j?.get("settings")) ?: return null
            val chats = j?.get("chats")?.array ?: return null
            return HerdrArchive(settings, chats.mapNotNull { ArchivedChat.from(it) }.sortedByDescending { it.archivedAt })
        }

        /** The agents whose sessions open again, so their chats can be archived. */
        val AGENTS = setOf("claude", "codex", "pi", "omp")

        /** The pane a tab is archived by: its agent's, when that agent's
         *  session can be opened again. */
        fun archivablePane(snapshot: HerdrSnapshot, tab: HerdrTab): HerdrPane? =
            snapshot.panes(tab).firstOrNull { it.agent in AGENTS }
    }
}

/** An `{error:{code,message}}` answer's words, or null when there is none. */
internal fun archiveError(j: JsonValue?): String? {
    val e = j?.get("error") ?: return null
    return e.string ?: e["message"]?.string ?: e["code"]?.string ?: "herdr error"
}

/** Archived chats under one heading: a workspace's. */
data class ArchiveGroup(val key: String, val label: String, val chats: List<ArchivedChat>)

/**
 * The list as it shows: only `space`'s chats when it is set, else every chat
 * under its workspace, in the computer's workspace order (workspaces herdr
 * no longer has last), newest first within each.
 */
fun archiveGroups(chats: List<ArchivedChat>, space: HerdrWorkspace?, snapshot: HerdrSnapshot): List<ArchiveGroup> {
    if (space != null) {
        val mine = chats.filter { it.isIn(space, snapshot) }
        return if (mine.isEmpty()) emptyList() else listOf(ArchiveGroup("id:" + space.id, space.label, mine))
    }
    val labels = LinkedHashMap<String, String>()
    snapshot.workspaces.forEach { labels["id:" + it.id] = it.label }
    val by = HashMap<String, MutableList<ArchivedChat>>()
    for (chat in chats) {
        var key = "id:" + chat.workspaceID
        if (chat.workspaceID.isEmpty() || key !in labels) key = "label:" + chat.workspace
        if (key !in labels) labels[key] = chat.workspace.ifEmpty { me.yetone.alma.support.L10n.tr("Other") }
        by.getOrPut(key) { mutableListOf() } += chat
    }
    // The computer's workspaces in its order, then the ones it no longer has by name.
    val known = snapshot.workspaces.size
    val keys = labels.keys.toList()
    val ordered = keys.take(known) + keys.drop(known).sortedBy { labels[it]!!.lowercase() }
    return ordered.mapNotNull { key -> by[key]?.let { ArchiveGroup(key, labels[key]!!, it) } }
}
