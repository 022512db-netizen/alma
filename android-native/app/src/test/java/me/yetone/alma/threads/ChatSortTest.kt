package me.yetone.alma.threads

import me.yetone.alma.chat.ChatThread
import me.yetone.alma.chat.ThreadLabel
import me.yetone.alma.chat.Workspace
import me.yetone.alma.networking.ProjectThreadSort
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Test

/** Pinned, Recent and Manual order for the chats inside a project card and
 *  a GTD section (X: @iamforu_); iOS ThreadGroupingTests.testPinnedAndRecentSorts. */
class ChatSortTest {
    private fun t(
        id: String, day: Int, ws: String? = "p", fav: Boolean = false,
        status: String? = null, labels: List<String> = emptyList(),
    ): ChatThread {
        val meta = mutableMapOf<String, Any?>()
        if (status != null) meta["gtdStatus"] = status
        if (labels.isNotEmpty()) meta["labelIds"] = labels
        val fields = mutableListOf<Pair<String, Any?>>(
            "id" to id,
            "updatedAt" to String.format("2026-01-%02dT00:00:00Z", day),
            "isFavorited" to fav,
        )
        if (ws != null) fields.add("workspaceId" to ws)
        if (meta.isNotEmpty()) fields.add("metadata" to meta)
        return ChatThread.from(JsonValue.of(*fields.toTypedArray()))!!
    }

    private val ws = Workspace.from(JsonValue.of("id" to "p", "name" to "Proj"))!!
    private val threads = listOf(
        t("a", 5), t("b", 1, fav = true), t("c", 4),
        t("x", 2, ws = null, fav = true), t("y", 6, ws = null),
    )
    private fun ids(g: ThreadGrouping.Group) = g.threads.map { it.id }

    @Test fun pinnedPutsStarsFirstInProjectsAndNoProject() {
        val g = ThreadGrouping.groups(threads, listOf(ws), sort = ChatSort.Pinned)
        assertEquals(listOf("b", "a", "c"), ids(g[0]))
        assertEquals(ThreadGrouping.UNCATEGORIZED, g[1].id)
        assertEquals(listOf("x", "y"), ids(g[1]))
    }

    @Test fun recentGoesByTimeAloneEverywhere() {
        val g = ThreadGrouping.groups(threads, listOf(ws), sort = ChatSort.Recent)
        assertEquals(listOf("a", "c", "b"), ids(g[0]))
        assertEquals(listOf("y", "x"), ids(g[1]))
    }

    @Test fun noPickKeepsTheOldOrder() {
        // Before the phone had a sort: stars first in a project, "No project" newest first.
        val g = ThreadGrouping.groups(threads, listOf(ws))
        assertEquals(listOf("b", "a", "c"), ids(g[0]))
        assertEquals(listOf("y", "x"), ids(g[1]))
    }

    @Test fun manualFollowsTheDraggedOrder() {
        val g = ThreadGrouping.groups(
            threads, listOf(ws),
            threadOrder = mapOf("p" to listOf("c", "a", "b")),
            threadSort = ProjectThreadSort.Manual, sort = ChatSort.Manual,
        )
        assertEquals(listOf("c", "a", "b"), ids(g[0]))
    }

    @Test fun gtdStatusesAndLabelsFollowTheSort() {
        val gtd = listOf(
            t("a", 5, status = "todo", labels = listOf("l")), t("b", 1, fav = true, status = "todo", labels = listOf("l")),
            t("c", 4, status = "todo"), t("d", 9, status = "todo", labels = listOf("l")),
        )
        val label = listOf(ThreadLabel("l", "Work", "#ff0000", 0))
        fun section(sort: ChatSort, id: String) =
            ThreadGrouping.gtdSections(gtd, label, sort = sort).first { it.id == id }.threads.map { it.id }
        assertEquals(listOf("d", "a", "c", "b"), section(ChatSort.Recent, "status-todo"))
        assertEquals(listOf("b", "d", "a", "c"), section(ChatSort.Pinned, "status-todo"))
        assertEquals(listOf("d", "a", "b"), section(ChatSort.Recent, "label-l"))
        assertEquals(listOf("b", "d", "a"), section(ChatSort.Pinned, "label-l"))
        // Unpicked, GTD is newest first, as before.
        assertEquals(listOf("d", "a", "c", "b"), ThreadGrouping.gtdSections(gtd, label).first { it.id == "status-todo" }.threads.map { it.id })
    }

    @Test fun pinnedIsStableAmongStars() {
        val gtd = listOf(t("s1", 3, fav = true, status = "todo"), t("s2", 8, fav = true, status = "todo"), t("n", 9, status = "todo"))
        assertEquals(listOf("s2", "s1", "n"),
            ThreadGrouping.gtdSections(gtd, emptyList(), sort = ChatSort.Pinned).first { it.id == "status-todo" }.threads.map { it.id })
    }

    @Test fun storedPicksResolveLikeIos() {
        assertEquals(ChatSort.Pinned, ChatSort.projects(null, ProjectThreadSort.Recent))
        assertEquals(ChatSort.Recent, ChatSort.projects("recent", ProjectThreadSort.Recent))
        assertEquals(ChatSort.Pinned, ChatSort.projects("pinned", ProjectThreadSort.Recent))
        assertEquals(ChatSort.Manual, ChatSort.projects("recent", ProjectThreadSort.Manual))
        assertEquals(ChatSort.Recent, ChatSort.gtd(null))
        assertEquals(ChatSort.Pinned, ChatSort.gtd("pinned"))
        assertEquals(ChatSort.Recent, ChatSort.gtd("manual"))
    }

    @Test fun eachLayoutOffersItsOwnSorts() {
        assertEquals(listOf(ChatSort.Pinned, ChatSort.Recent, ChatSort.Manual), ChatSort.options(ThreadsLayout.Projects))
        assertEquals(listOf(ChatSort.Pinned, ChatSort.Recent), ChatSort.options(ThreadsLayout.Projects, paired = false))
        assertEquals(listOf(ChatSort.Pinned, ChatSort.Recent), ChatSort.options(ThreadsLayout.Gtd))
        assertEquals(emptyList<ChatSort>(), ChatSort.options(ThreadsLayout.Recents))
    }
}
