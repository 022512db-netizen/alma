package me.yetone.alma.threads

import me.yetone.alma.chat.ChatThread
import me.yetone.alma.chat.Workspace
import me.yetone.alma.networking.AppSettings
import me.yetone.alma.networking.ProjectThreadSort
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Test

/** Project chats default to recent activity even when a saved drag order exists;
 *  manual mode applies the computer's dragged order (Discord: zyd147_79408, 不想睡觉). */
class DragOrderTest {
    private fun thread(id: String, day: Int, ws: String? = "p"): ChatThread {
        val fields = mutableListOf<Pair<String, Any?>>(
            "id" to id,
            "updatedAt" to String.format("2026-01-%02dT00:00:00Z", day),
        )
        if (ws != null) fields.add("workspaceId" to ws)
        return ChatThread.from(JsonValue.of(*fields.toTypedArray()))!!
    }

    @Test fun followsTheComputersOrder() {
        val ids = listOf("n", "a", "b", "c")
        val threads = ids.map { id -> ChatThread.from(JsonValue.of("id" to id))!! }
        assertEquals(listOf("n", "c", "a", "b"), ThreadGrouping.dragOrdered(threads, listOf("c", "a", "b")).map { it.id })
        assertEquals(ids, ThreadGrouping.dragOrdered(threads, null).map { it.id })
    }

    @Test fun defaultsToRecentActivityAndHonorsManualSort() {
        val ws = Workspace.from(JsonValue.of("id" to "p", "name" to "Proj"))!!
        val threads = listOf(thread("a", 5), thread("b", 4), thread("c", 3), thread("n", 9))
        val recent = ThreadGrouping.groups(threads, listOf(ws), threadOrder = mapOf("p" to listOf("c", "a", "b")))
        assertEquals(listOf("n", "a", "b", "c"), recent[0].threads.map { it.id })

        val manual = ThreadGrouping.groups(
            threads, listOf(ws),
            threadOrder = mapOf("p" to listOf("c", "a", "b")),
            threadSort = ProjectThreadSort.Manual,
        )
        assertEquals(listOf("n", "c", "a", "b"), manual[0].threads.map { it.id })
    }

    @Test fun readsSortModeAndOrderFromSettings() {
        val defaultJson = JsonValue.of("ui" to JsonValue.of("projectThreadOrder" to JsonValue.of("p" to listOf("c", "a"))))
        val parsedDefault = AppSettings.from(defaultJson)
        assertEquals(mapOf("p" to listOf("c", "a")), parsedDefault.projectThreadOrder)
        assertEquals(ProjectThreadSort.Recent, parsedDefault.projectThreadSort)

        val manualJson = JsonValue.of("ui" to JsonValue.of("projectThreadSort" to "manual"))
        assertEquals(ProjectThreadSort.Manual, AppSettings.from(manualJson).projectThreadSort)
    }
}
