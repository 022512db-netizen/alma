package me.yetone.alma.chat

import me.yetone.alma.app.WarmModels
import me.yetone.alma.support.JsonValue
import org.junit.Assert.*
import org.junit.Test
import java.time.Instant

/**
 * Discord (Android): switching to home's conversation hitched and pulled
 * 2–3 MB over the relay every time: each visit built a fresh model and
 * fetched the last 300 messages, tool output and all. A closed chat now
 * stays warm, and a refetch of a loaded chat asks for a short tail and
 * keeps the rows it holds before it.
 */
class ThreadResyncWindowTest {
    private val t0: Instant = Instant.parse("2026-11-21T10:00:00Z")
    private fun at(s: Long): Instant = t0.plusSeconds(s)

    private fun msg(id: String, text: String = id) = ChatMessage(
        id = id,
        threadId = "t1",
        role = if (id.startsWith("u")) MessageRole.User else MessageRole.Assistant,
        parts = listOf(Part.from(JsonValue.parse("""{"type":"text","text":"$text"}""")!!)),
        metadata = MessageMetadata(JsonValue.parse("{}")!!),
        createdAt = Instant.EPOCH,
    )

    private fun ids(l: List<ChatMessage>) = l.map { it.id }
    private val path = (1..10).map { if (it % 2 == 1) "u$it" else "a$it" }
    private val all = path.map { msg(it) }

    @Test fun aRefetchKeepsTheHeldRowsBeforeItsShortWindow() {
        val ledger = ThreadLedger()
        val held = all.subList(2, 8) // u3…a8, with u1/a2 still on the computer
        val ticket = ledger.beginFetch(at(1))
        val window = all.subList(6, 10) // offset 6: u7…a10
        val w = ledger.withHeldPrefix(held, window, 6, path, ticket.requestedAt)
        assertEquals(path.subList(2, 10), ids(w.snapshot))
        assertEquals(2, w.earlier)
        val r = ledger.applyFetch(ticket, held, w.snapshot, path, path.subList(2, 8))!!
        assertEquals(path.subList(2, 10), ids(r.messages))
    }

    @Test fun heldRowsStopWhereThePathChangedBeforeTheWindow() {
        val ledger = ThreadLedger()
        // a4 was retried on the computer while the phone wasn't listening:
        // a4b replaced it. Keeping u3 and a4 would leave a hole where a4b is.
        val held = listOf(msg("u3"), msg("a4"), msg("u5"))
        val newPath = listOf("u1", "a2", "u3", "a4b", "u5", "a6")
        val ticket = ledger.beginFetch(at(1))
        val w = ledger.withHeldPrefix(held, listOf(msg("u5"), msg("a6")), 4, newPath, ticket.requestedAt)
        assertEquals(listOf("u5", "a6"), ids(w.snapshot))
        assertEquals(4, w.earlier)
        val r = ledger.applyFetch(ticket, held, w.snapshot, newPath, emptyList())!!
        assertEquals(listOf("u5", "a6"), ids(r.messages))
    }

    @Test fun aHeldRowWrittenLiveAfterTheRequestStays() {
        val ledger = ThreadLedger()
        val held = listOf(msg("u3"), msg("a4"), msg("u5"))
        val ticket = ledger.beginFetch(at(1))
        // a4 streamed in after the request went out: the path is too old to list it.
        ledger.markLiveWrite("a4", at(2))
        val w = ledger.withHeldPrefix(held, listOf(msg("u5")), 3, listOf("u1", "a2", "u3", "u5"), ticket.requestedAt)
        assertEquals(listOf("u3", "a4", "u5"), ids(w.snapshot))
        assertEquals(2, w.earlier)
    }

    @Test fun aPathThatDoesNotLineUpKeepsEveryHeldRow() {
        val ledger = ThreadLedger()
        val held = all.subList(2, 8)
        val w = ledger.withHeldPrefix(held, all.subList(6, 10), 6, emptyList(), at(0))
        assertEquals(path.subList(2, 10), ids(w.snapshot))
        assertEquals(2, w.earlier)
    }

    @Test fun noOverlapTakesTheWindowAloneAndPagesTheRestBack() {
        val ledger = ThreadLedger()
        val ticket = ledger.beginFetch(at(1))
        val w = ledger.withHeldPrefix(all.subList(0, 2), all.subList(8, 10), 8, path, ticket.requestedAt)
        assertEquals(listOf("u9", "a10"), ids(w.snapshot))
        assertEquals(8, w.earlier)
    }

    @Test fun aFirstLoadIsTheWindow() {
        val ledger = ThreadLedger()
        val w = ledger.withHeldPrefix(emptyList(), all.subList(6, 10), 6, path, at(0))
        assertEquals(path.subList(6, 10), ids(w.snapshot))
        assertEquals(6, w.earlier)
        val whole = ledger.withHeldPrefix(emptyList(), all, null, path, at(0))
        assertEquals(0, whole.earlier)
    }

    @Test fun warmModelsKeepTheNewestAndHandBackTheOverflow() {
        val warm = WarmModels<String>(2)
        assertEquals(emptyList<String>(), warm.add("home"))
        assertEquals(emptyList<String>(), warm.add("other"))
        // Home closed again: newest, so "other" is the oldest now.
        assertEquals(emptyList<String>(), warm.add("home"))
        assertEquals(listOf("other"), warm.add("third"))
        assertTrue("home" in warm)
        assertTrue(warm.remove("home"))
        assertFalse("home" in warm)
        assertEquals(1, warm.size)
    }
}
