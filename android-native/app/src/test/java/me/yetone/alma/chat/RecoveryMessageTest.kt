package me.yetone.alma.chat

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** Startup recovery's injected turn: by mark, by source, or (old rows) by
 *  envelope; never the user or the assistant; a run of them is one chip.
 *  The same cases as shared/lib/recoveryMessage.test.ts and iOS. */
class RecoveryMessageTest {
    private val envelope = "[System: The app was restarted while you were in the middle of a task. Your previous generation was interrupted.\\nLast tools: Bash: {\\\"command\\\":\\\"cd ~/workspace && go test ./...\\\"}\\nPlease review what you were doing and continue where you left off.]"

    private fun row(id: String, text: String, meta: String = "{}", role: String = "user"): ChatMessage =
        ChatMessage.from(JsonValue.parse("""{"id":"$id","threadId":"t","message":{"role":"$role","parts":[{"type":"text","text":"$text"}]},"metadata":$meta}""")!!)!!

    @Test
    fun recognisedByMarkSourceAndHistoricalEnvelope() {
        assertTrue(row("a", envelope, """{"isRecoveryInjected":true,"source":"recovery"}""").isRecoveryInjected)
        assertTrue(row("b", "anything", """{"source":"recovery","automated":true}""").isRecoveryInjected)
        assertTrue("old rows carry no metadata", row("c", envelope).isRecoveryInjected)
        assertTrue(row("d", "[System: The app was restarted mid-task. 1 interrupted subagent(s) were resumed]").isRecoveryInjected)
    }

    @Test
    fun neverTheUserOrTheAssistant() {
        assertFalse(row("e", "hello").isRecoveryInjected)
        assertFalse(row("f", "why did I see [System: The app was restarted mid-task").isRecoveryInjected)
        assertFalse(row("g", envelope, """{"source":"recovery"}""", role = "assistant").isRecoveryInjected)
    }

    @Test
    fun aRunOfRecoveriesIsOneChip() {
        val msgs = listOf(row("u", "run the tests"), row("r1", envelope, """{"isRecoveryInjected":true}"""), row("r2", envelope), row("a", "done", role = "assistant"), row("r3", envelope))
        assertEquals(setOf("r2"), RecoveryMessage.repeats(msgs))
    }
}
