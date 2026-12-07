package me.yetone.alma.threads

import me.yetone.alma.networking.AppSettings
import me.yetone.alma.support.JsonValue
import me.yetone.alma.chat.ChatThread
import org.junit.Assert.assertEquals
import org.junit.Test

/** A project's chats follow the order they were dragged to on the computer;
 *  newer chats the order doesn't know lead (Discord: zyd147_79408). */
class DragOrderTest {
    @Test fun followsTheComputersOrder() {
        val ids = listOf("n", "a", "b", "c")
        val threads = ids.map { id -> ChatThread.from(JsonValue.of("id" to id))!! }
        assertEquals(listOf("n", "c", "a", "b"), ThreadGrouping.dragOrdered(threads, listOf("c", "a", "b")).map { it.id })
        assertEquals(ids, ThreadGrouping.dragOrdered(threads, null).map { it.id })
    }

    @Test fun readsItFromSettings() {
        val json = JsonValue.of("ui" to JsonValue.of("projectThreadOrder" to JsonValue.of("p" to listOf("c", "a"))))
        assertEquals(mapOf("p" to listOf("c", "a")), AppSettings.from(json).projectThreadOrder)
    }
}
