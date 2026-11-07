package me.yetone.alma.chat

import me.yetone.alma.support.JsonValue
import org.junit.Assert.*
import org.junit.Test
import java.time.Instant

/**
 * Discord (cheers_mem): opening a long thread showed its history out of
 * order, the newest reply hard to find, the scroll jumping; entering and
 * leaving repeatedly made it reliable. A thread's GET takes seconds over
 * the relay, several overlap, and whichever landed last replaced the list:
 * an older snapshot undid a newer one, and the first load threw away what
 * the socket had written while it was in flight.
 */
class ThreadFetchRaceTest {
    private val t0: Instant = Instant.parse("2026-11-07T10:00:00Z")
    private fun at(s: Long): Instant = t0.plusSeconds(s)

    private fun msg(id: String, role: MessageRole = MessageRole.Assistant, text: String = id, meta: String = "{}") = ChatMessage(
        id = id,
        threadId = "t1",
        role = role,
        parts = listOf(Part.from(JsonValue.parse("""{"type":"text","text":"$text"}""")!!)),
        metadata = MessageMetadata(JsonValue.parse(meta)!!),
        createdAt = Instant.EPOCH,
    )

    private fun ids(l: List<ChatMessage>) = l.map { it.id }

    private val u1 = msg("u1", MessageRole.User)
    private val a1 = msg("a1")
    private val u2 = msg("u2", MessageRole.User)
    private val a2 = msg("a2")

    @Test fun anOlderFetchLandingAfterANewerOneIsDropped() {
        val ledger = ThreadLedger()
        val older = ledger.beginFetch(at(0))
        val newer = ledger.beginFetch(at(1))

        val n = ledger.applyFetch(newer, emptyList(), listOf(u1, a1, u2, a2), listOf("u1", "a1", "u2", "a2"), emptyList())!!
        assertEquals(listOf("u1", "a1", "u2", "a2"), ids(n.messages))

        // The first request's (smaller, older) answer arrives last.
        assertNull(ledger.applyFetch(older, n.messages, listOf(u1, a1), listOf("u1", "a1"), n.activePath))
    }

    @Test fun anOlderFetchLandingFirstStillAppliesAndTheNewerOneSettlesIt() {
        val ledger = ThreadLedger()
        val older = ledger.beginFetch(at(0))
        val newer = ledger.beginFetch(at(1))
        val o = ledger.applyFetch(older, emptyList(), listOf(u1, a1), listOf("u1", "a1"), emptyList())!!
        assertEquals(listOf("u1", "a1"), ids(o.messages))
        val n = ledger.applyFetch(newer, o.messages, listOf(u1, a1, u2, a2), listOf("u1", "a1", "u2", "a2"), o.activePath)!!
        assertEquals(listOf("u1", "a1", "u2", "a2"), ids(n.messages))
    }

    @Test fun aFirstLoadKeepsWhatTheSocketWroteWhileItWasInFlight() {
        val ledger = ThreadLedger()
        val fetch = ledger.beginFetch(at(0))
        // The reply streams in while the multi-megabyte GET is on its way.
        val streamed = msg("a2", text = "streamed far ahead")
        ledger.markLiveWrite("a2", at(2))
        val live = listOf(streamed)

        // The old first-load path (prev = null) lost it.
        assertEquals(listOf("u1", "a1", "u2"), ids(ThreadLedger().reconcile(null, listOf(u1, a1, u2), at(0)).messages))

        val r = ledger.applyFetch(fetch, live, listOf(u1, a1, u2), listOf("u1", "a1", "u2"), listOf("a2"))!!
        assertEquals(listOf("u1", "a1", "u2", "a2"), ids(r.messages))
        assertEquals(listOf("u1", "a1", "u2", "a2"), r.activePath)
    }

    @Test fun aSnapshotDoesNotRewindAMessageWrittenAfterItWasRequested() {
        val ledger = ThreadLedger()
        val fetch = ledger.beginFetch(at(0))
        ledger.markLiveWrite("a2", at(3))
        val live = listOf(u1, a1, u2, msg("a2", text = "long streamed answer"))
        val r = ledger.applyFetch(fetch, live, listOf(u1, a1, u2, msg("a2", text = "long")), listOf("u1", "a1", "u2", "a2"), listOf("u1", "a1", "u2", "a2"))!!
        assertEquals("long streamed answer", r.messages.last().parts[0].text)
        assertFalse(ledger.snapshotIsCurrent("a2", at(0)))
        assertTrue(ledger.snapshotIsCurrent("a1", at(0)))
    }

    @Test fun aSnapshotLackingALiveMessageDropsItOnlyWhenRequestedAfterTheWrite() {
        // Written after the request: the snapshot is too old to know it.
        run {
            val ledger = ThreadLedger()
            val fetch = ledger.beginFetch(at(0))
            ledger.markLiveWrite("a2", at(1))
            val r = ledger.applyFetch(fetch, listOf(u1, a1, u2, a2), listOf(u1, a1, u2), listOf("u1", "a1", "u2"), listOf("u1", "a1", "u2", "a2"))!!
            assertEquals(listOf("u1", "a1", "u2", "a2"), ids(r.messages))
            assertTrue(r.dropped.isEmpty())
        }
        // Written before it: the server no longer has it (compacted away, another version).
        run {
            val ledger = ThreadLedger()
            ledger.markLiveWrite("a2", at(0))
            val fetch = ledger.beginFetch(at(1))
            val r = ledger.applyFetch(fetch, listOf(u1, a1, u2, a2), listOf(u1, a1, u2), listOf("u1", "a1", "u2"), listOf("u1", "a1", "u2", "a2"))!!
            assertEquals(listOf("u1", "a1", "u2"), ids(r.messages))
            assertEquals(listOf("a2"), r.dropped)
        }
    }

    @Test fun anOptimisticSendBeforeTheFirstLoadSurvivesIt() {
        val ledger = ThreadLedger()
        val fetch = ledger.beginFetch(at(0))
        val opt = msg("optimistic-1", MessageRole.User)
        val r = ledger.applyFetch(fetch, listOf(opt), listOf(u1, a1), listOf("u1", "a1"), emptyList())!!
        assertEquals(listOf("u1", "a1", "optimistic-1"), ids(r.messages))
    }

    @Test fun theActivePathOrdersTheListWithLiveExtrasAfterIt() {
        // An update to an older message reached the socket before its row
        // was in the list, so it was appended at the end.
        val list = listOf(u1, u2, a2, a1, msg("optimistic-9", MessageRole.User))
        val ordered = ThreadLedger.orderedByPath(list, listOf("u1", "a1", "u2", "a2"))
        assertEquals(listOf("u1", "a1", "u2", "a2", "optimistic-9"), ids(ordered))
        // Already in order: the same list back.
        assertSame(ordered, ThreadLedger.orderedByPath(ordered, listOf("u1", "a1", "u2", "a2")))
        // No path known: untouched.
        assertSame(list, ThreadLedger.orderedByPath(list, emptyList()))
    }

    @Test fun aFetchWithoutAPathKeepsTheSnapshotOrder() {
        val ledger = ThreadLedger()
        val fetch = ledger.beginFetch(at(0))
        ledger.markLiveWrite("a2", at(1))
        val r = ledger.applyFetch(fetch, listOf(a2), listOf(u1, a1, u2), emptyList(), listOf("a2"))!!
        assertEquals(listOf("u1", "a1", "u2", "a2"), ids(r.messages))
    }
}
