package me.yetone.alma.threads

import me.yetone.alma.chat.ChatThread
import me.yetone.alma.chat.Workspace
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Test

/** Pinned and Recent for the chats inside a project card and a GTD
 *  section (X: @iamforu_). */
class ChatSortTest {
    private fun t(id: String, day: Int, fav: Boolean = false, status: String? = null): ChatThread {
        val fields = mutableListOf<Pair<String, Any?>>(
            "id" to id,
            "updatedAt" to String.format("2026-01-%02dT00:00:00Z", day),
            "workspaceId" to "p",
            "isFavorited" to fav,
        )
        if (status != null) fields.add("metadata" to mapOf("gtdStatus" to status))
        return ChatThread.from(JsonValue.of(*fields.toTypedArray()))!!
    }

    private val ws = Workspace.from(JsonValue.of("id" to "p", "name" to "Proj"))!!
    private val threads = listOf(t("a", 5), t("star", 1, fav = true), t("b", 9))

    @Test fun projectsPinnedPutsStarsFirst() {
        assertEquals(listOf("star", "b", "a"), ThreadGrouping.groups(threads, listOf(ws), pinnedFirst = true)[0].threads.map { it.id })
    }

    @Test fun projectsRecentGoesByTimeAlone() {
        assertEquals(listOf("b", "a", "star"), ThreadGrouping.groups(threads, listOf(ws), pinnedFirst = false)[0].threads.map { it.id })
    }

    @Test fun gtdSectionsFollowTheSort() {
        val todo = listOf(t("a", 5, status = "todo"), t("star", 1, fav = true, status = "todo"), t("b", 9, status = "todo"))
        fun todoIds(pinned: Boolean) = ThreadGrouping.gtdSections(todo, emptyList(), pinnedFirst = pinned).first { it.id == "status-todo" }.threads.map { it.id }
        assertEquals(listOf("b", "a", "star"), todoIds(false))
        assertEquals(listOf("star", "b", "a"), todoIds(true))
    }

    @Test fun eachLayoutOffersItsOwnSorts() {
        assertEquals(listOf(ChatSort.Pinned, ChatSort.Recent, ChatSort.Manual), ChatSort.options(ThreadsLayout.Projects))
        assertEquals(listOf(ChatSort.Pinned, ChatSort.Recent), ChatSort.options(ThreadsLayout.Gtd))
        assertEquals(emptyList<ChatSort>(), ChatSort.options(ThreadsLayout.Recents))
    }
}
