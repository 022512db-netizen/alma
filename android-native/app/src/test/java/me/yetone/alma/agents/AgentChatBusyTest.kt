package me.yetone.alma.agents

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.time.Instant

/** The chat, read from the agent's session file, has it at work on its next
 *  step with no call waiting: the "Waiting for you" card stays away whatever
 *  the screen says (agy "Generating…" with the message above its input box
 *  read as a choice, X: @Orz_C). As the desktop's herdr.ChatBusy. */
class AgentChatBusyTest {
    private val now = Instant.parse("2026-12-07T06:20:00Z")

    private fun item(kind: HerdrChatItem.Kind, agoSec: Long?, done: Boolean? = null) = HerdrChatItem(
        id = "i", kind = kind, text = null, images = emptyList(),
        tool = done?.let { HerdrToolCall(id = "t1", name = "Bash", summary = null, input = emptyMap(), result = null, resultImages = emptyList(), isError = false, done = it) },
        queued = false, time = agoSec?.let { now.minusSeconds(it) },
    )

    @Test fun atWork() {
        val user = item(HerdrChatItem.Kind.User, 5)
        assertTrue(HerdrChatItem.busy(listOf(user), now))
        assertTrue(HerdrChatItem.busy(listOf(user, item(HerdrChatItem.Kind.Thinking, 1)), now))
        assertTrue(HerdrChatItem.busy(listOf(user, item(HerdrChatItem.Kind.Tool, 1, done = true)), now))
    }

    @Test fun mayAsk() {
        val user = item(HerdrChatItem.Kind.User, 5)
        // "Run this command? 1. Yes…": the call is written before it waits.
        assertFalse(HerdrChatItem.busy(listOf(user, item(HerdrChatItem.Kind.Tool, 1, done = false)), now))
        assertFalse(HerdrChatItem.busy(listOf(user, item(HerdrChatItem.Kind.Assistant, 1)), now))
        assertFalse(HerdrChatItem.busy(listOf(user, item(HerdrChatItem.Kind.Notice, 1)), now))
        assertFalse(HerdrChatItem.busy(listOf(item(HerdrChatItem.Kind.User, 11 * 60)), now))
        assertFalse(HerdrChatItem.busy(listOf(item(HerdrChatItem.Kind.User, null)), now))
        assertFalse(HerdrChatItem.busy(emptyList(), now))
    }
}
