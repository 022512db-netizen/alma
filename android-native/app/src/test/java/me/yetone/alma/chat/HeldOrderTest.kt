package me.yetone.alma.chat

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Test
import java.time.Instant

/**
 * X (@JonahFu): after a compaction the next reply's thinking showed as
 * answer text at the end of the answer before it, with the user's message
 * under the reply. A fetch that lacked the message put it back at the end
 * of the list; a message the list held goes back where it stood.
 */
class HeldOrderTest {
    private val t0: Instant = Instant.parse("2026-12-09T10:00:00Z")

    private fun msg(id: String, role: MessageRole = MessageRole.Assistant, meta: String = "{}") = ChatMessage(
        id = id,
        threadId = "t1",
        role = role,
        parts = listOf(Part.from(JsonValue.parse("""{"type":"text","text":"$id"}""")!!)),
        metadata = MessageMetadata(JsonValue.parse(meta)!!),
        createdAt = Instant.EPOCH,
    )

    private fun ids(l: List<ChatMessage>) = l.map { it.id }

    @Test fun aLiveMessageTheFetchLacksStaysAboveTheRowsAfterIt() {
        val ledger = ThreadLedger()
        val fetch = ledger.beginFetch(t0)
        ledger.markLiveWrite("u2", t0.plusSeconds(1))
        val prev = listOf(msg("u1", MessageRole.User), msg("a1"), msg("u2", MessageRole.User), msg("c1"), msg("a2"))
        val snapshot = listOf(msg("u1", MessageRole.User), msg("a1"), msg("c1"), msg("a2"))
        val r = ledger.applyFetch(fetch, prev, snapshot, listOf("u1", "a1", "c1", "a2"), listOf("u1", "a1", "u2", "c1", "a2"))!!
        assertEquals(listOf("u1", "a1", "u2", "c1", "a2"), ids(r.messages))
        assertEquals(listOf("u1", "a1", "u2", "c1", "a2"), r.activePath)
    }

    @Test fun anUnclaimedSendStaysInPlace() {
        val ledger = ThreadLedger()
        val fetch = ledger.beginFetch(t0)
        val prev = listOf(msg("a1"), msg("optimistic-7", MessageRole.User, """{"optimisticId":"optimistic-7"}"""), msg("a2"))
        val r = ledger.applyFetch(fetch, prev, listOf(msg("a1"), msg("a2")), listOf("a1", "a2"), listOf("a1", "a2"))!!
        assertEquals(listOf("a1", "optimistic-7", "a2"), ids(r.messages))
    }

    @Test fun aSendThatWasLastStaysLast() {
        val ledger = ThreadLedger()
        val fetch = ledger.beginFetch(t0)
        val prev = listOf(msg("a1"), msg("optimistic-8", MessageRole.User))
        val r = ledger.applyFetch(fetch, prev, listOf(msg("a1"), msg("a1b")), listOf("a1", "a1b"), listOf("a1"))!!
        assertEquals(listOf("a1", "a1b", "optimistic-8"), ids(r.messages))
    }
}
