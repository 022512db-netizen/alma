package me.yetone.alma.agents

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import kotlinx.coroutines.runBlocking
import java.nio.file.Files

/** Opening a herdr chat the phone has shown before starts from the page kept
 *  on disk (AgentCache). That page goes in from AgentChatModel's `init`,
 *  which matched its sent messages with a regex declared further down the
 *  class — still null while `init` ran — so every chat whose kept page had a
 *  message of the user's crashed the app as it opened, every time (X:
 *  @Orz_C). */
class AgentChatCachedPageTest {
    @Test fun aChatOpensFromItsKeptPage() {
        val dir = Files.createTempDirectory("agent-cache").toFile()
        try {
            val pane = "w1:p1"
            java.io.File(dir, AgentCache.chatFile(pane)).writeText(
                """
                {"start": 0, "end": 3, "items": [
                  {"id": "u1", "kind": "user", "text": "fix the  build\nplease"},
                  {"id": "a1", "kind": "assistant", "text": "Done."},
                  {"id": "u2", "kind": "user", "text": "thanks"}
                ]}
                """.trimIndent(),
            )
            val model = AgentChatModel(pane, AgentCache(dir))
            assertTrue("read off the thread that opens the chat", model.items.isEmpty())
            assertTrue("and no spinner meanwhile", model.opening)
            runBlocking { model.restore() }
            assertEquals(listOf("u1", "a1", "u2"), model.items.map { it.id })
            assertFalse(model.opening)
        } finally {
            dir.deleteRecursively()
        }
    }
}
