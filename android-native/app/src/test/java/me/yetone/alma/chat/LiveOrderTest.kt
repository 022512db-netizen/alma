package me.yetone.alma.chat

import me.yetone.alma.support.JsonValue
import org.junit.Assert.*
import org.junit.Test
import java.time.Instant

/**
 * X (Xezn_w): with several tasks sending results back at once, the Android
 * chat showed messages out of order, the context not matching up until a
 * reload. Each live row re-sorted the whole list by the active path, and a
 * row the path did not list yet (a reply streaming in, a message being
 * sent) sank below every later arrival. iOS keeps arrival order.
 */
class LiveOrderTest {
    private fun msg(id: String, role: MessageRole = MessageRole.Assistant, meta: String = "{}") = ChatMessage(
        id = id,
        threadId = "t1",
        role = role,
        parts = listOf(Part.from(JsonValue.parse("""{"type":"text","text":"$id"}""")!!)),
        metadata = MessageMetadata(JsonValue.parse(meta)!!),
        createdAt = Instant.EPOCH,
    )

    private fun ids(l: List<ChatMessage>) = l.map { it.id }

    /** ThreadModel.mergeLive. */
    private fun mergeLive(ledger: ThreadLedger, messages: List<ChatMessage>, m: ChatMessage, path: List<String>): List<ChatMessage> {
        val list = messages.toMutableList()
        val before = list.size
        ledger.merge(m, list)
        return if (list.size != before + 1) list else ThreadLedger.placedByPath(list, path)
    }

    @Test fun resultsLandingWhileAReplyStreamsComeAfterIt() {
        val ledger = ThreadLedger()
        var path = listOf("u1", "a1", "u2")
        var list = listOf(msg("u1", MessageRole.User), msg("a1"), msg("u2", MessageRole.User))
        // The reply's first event is a message_streaming: on screen, not on the path yet.
        list = mergeLive(ledger, list, msg("a2"), path)
        // Two tasks report back (message_added, appended to the path).
        path = path + "n1"
        list = mergeLive(ledger, list, msg("n1"), path)
        path = path + "n2"
        list = mergeLive(ledger, list, msg("n2"), path)
        assertEquals(listOf("u1", "a1", "u2", "a2", "n1", "n2"), ids(list))
        // What the old re-sort made of it.
        assertEquals(listOf("u1", "a1", "u2", "n1", "n2", "a2"), ids(ThreadLedger.orderedByPath(list, path)))
    }

    @Test fun aMessageBeingSentStaysAboveResultsThatArriveAfterIt() {
        val ledger = ThreadLedger()
        var path = listOf("u1", "a1")
        var list = listOf(msg("u1", MessageRole.User), msg("a1"))
        list = mergeLive(ledger, list, msg("optimistic-1", MessageRole.User), path)
        path = path + "n1"
        list = mergeLive(ledger, list, msg("n1"), path)
        assertEquals(listOf("u1", "a1", "optimistic-1", "n1"), ids(list))
        // The server's row takes the bubble's place.
        path = path + "u2"
        list = mergeLive(ledger, list, msg("u2", MessageRole.User, """{"optimisticId":"optimistic-1"}"""), path)
        assertEquals(listOf("u1", "a1", "u2", "n1"), ids(list))
    }

    @Test fun anOlderRowArrivingLateStillGoesWhereThePathPutsIt() {
        val ledger = ThreadLedger()
        val path = listOf("u1", "a1", "u2", "a2")
        val list = listOf(msg("u1", MessageRole.User), msg("u2", MessageRole.User), msg("a2"))
        assertEquals(listOf("u1", "a1", "u2", "a2"), ids(mergeLive(ledger, list, msg("a1"), path)))
    }

    @Test fun rowsAlreadyShownNeverMove() {
        // The path (a thread_updated) disagrees with what is shown; a new row
        // at its end changes nothing above it.
        val list = listOf(msg("u1", MessageRole.User), msg("b"), msg("a"), msg("c"))
        val placed = ThreadLedger.placedByPath(list, listOf("u1", "a", "b", "c"))
        assertSame(list, placed)
        // Off the path: left at the end.
        val off = list + msg("x")
        assertSame(off, ThreadLedger.placedByPath(off, listOf("u1", "a", "b", "c")))
    }
}
