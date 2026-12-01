package me.yetone.alma.threads

import me.yetone.alma.chat.ChatThread
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** A project's chat filters narrow together and survive a round trip in
 *  the desktop's bits (Discord: Been). */
class ProjectChatFilterTest {
    private fun t(id: String, renamed: Boolean): ChatThread =
        ChatThread.from(JsonValue.of("id" to id, "createdAt" to "2026-01-01T00:00:00Z", "metadata" to mapOf("titleByUser" to renamed)))!!

    @Test fun narrowsAndRoundTrips() {
        val renamed = t("r", true)
        val plain = t("p", false)
        assertTrue(renamed.titleByUser)
        assertFalse(plain.titleByUser)
        val f = ProjectChatFilter.UNRENAMED or ProjectChatFilter.UNREAD
        assertFalse(ProjectChatFilter.matches(f, renamed, waiting = false, unread = true))
        assertFalse(ProjectChatFilter.matches(f, plain, waiting = false, unread = false))
        assertTrue(ProjectChatFilter.matches(f, plain, waiting = false, unread = true))
        assertFalse(ProjectChatFilter.matches(ProjectChatFilter.WAITING, plain, waiting = false, unread = true))
        assertTrue(ProjectChatFilter.matches(ProjectChatFilter.WAITING, plain, waiting = true, unread = false))
        assertEquals(mapOf("a" to f), ProjectChatFilter.decode(ProjectChatFilter.encode(mapOf("a" to f, "b" to 0))))
        assertEquals(mapOf("x" to ProjectChatFilter.WAITING), ProjectChatFilter.decode("""{"x":2,"y":0}"""))
        assertNull(ProjectChatFilter.encode(emptyMap()))
        assertEquals(emptyMap<String, Int>(), ProjectChatFilter.decode(null))
    }
}
