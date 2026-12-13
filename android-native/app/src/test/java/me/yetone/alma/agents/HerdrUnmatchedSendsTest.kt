package me.yetone.alma.agents

import org.junit.Assert.assertEquals
import org.junit.Test

/** A new tab's first message, sent from the new-chat page, and the chat
 *  opened minutes later: the agent had written dozens of rows under the
 *  message, only the page's last 20 were matched, and the sent bubble stayed
 *  at the bottom — the message twice. */
class HerdrUnmatchedSendsTest {
    private fun user(id: String, text: String) = HerdrChatItem(
        id = id, kind = HerdrChatItem.Kind.User, text = text, images = emptyList(), tool = null, queued = false,
        time = java.time.Instant.now(),
    )
    private fun reply(id: String) = HerdrChatItem(
        id = id, kind = HerdrChatItem.Kind.Assistant, text = "step", images = emptyList(), tool = null, queued = false,
        time = java.time.Instant.now(),
    )

    @Test fun theFirstMessageAtTheTopOfALatePageIsTaken() {
        val page = listOf(user("u1", "https://x.com/a/status/1?s=46")) + (0 until 40).map { reply("a$it") }
        val sent = listOf(user("sending-1", "https://x.com/a/status/1?s=46"))
        assertEquals(emptyList<String>(), herdrUnmatchedSends(sent, page, emptyMap()).map { it.id })
    }

    @Test fun onlyWhatCameAfterTheSendCounts() {
        val s1 = user("sending-1", "continue")
        val page = listOf(user("u1", "continue"), reply("a1"), user("u2", "other"))
        assertEquals(listOf("sending-1"), herdrUnmatchedSends(listOf(s1), page, mapOf("sending-1" to "u1")).map { it.id })
        assertEquals(emptyList<String>(), herdrUnmatchedSends(listOf(s1), page, emptyMap()).map { it.id })
        // The page starts past what the chat held: all of it came after.
        assertEquals(emptyList<String>(), herdrUnmatchedSends(listOf(s1), page, mapOf("sending-1" to "gone")).map { it.id })
    }

    @Test fun eachUserMessageStandsForOneSend() {
        val sends = listOf(user("sending-1", "go on"), user("sending-2", "go  on"))
        val one = listOf(user("u1", "go on"))
        assertEquals(listOf("sending-2"), herdrUnmatchedSends(sends, one, emptyMap()).map { it.id })
        assertEquals(emptyList<String>(), herdrUnmatchedSends(sends, one + user("u2", "go on"), emptyMap()).map { it.id })
    }
}
