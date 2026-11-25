package me.yetone.alma.threads

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import java.time.Instant

/** Recently Deleted: GET /api/trash/threads read into the list, and the
 *  days each chat has left. */
class RecentlyDeletedTest {
    private val answer = """
        {"threads":[
          {"id":"old","title":"Plan the Tokyo trip","deletedAt":"2026-11-01T10:00:00.000Z","expiresAt":"2026-12-01T10:00:00.000Z","messageCount":12},
          {"id":"new","title":"","deletedAt":"2026-11-20T08:30:00.000Z","expiresAt":"2026-12-20T08:30:00.000Z","messageCount":3},
          {"title":"no id","deletedAt":"2026-11-21T08:30:00.000Z"}
        ]}
    """.trimIndent()

    @Test fun readsTheListNewestDeletedFirst() {
        val list = TrashedThread.list(JsonValue.parse(answer))
        // A chat without an id can't be restored or deleted: it is left out.
        assertEquals(listOf("new", "old"), list.map { it.id })
        assertEquals("New chat", list[0].displayTitle)
        assertEquals(3, list[0].messageCount)
        assertEquals(Instant.parse("2026-12-01T10:00:00Z"), list[1].expiresAt)
        assertEquals(emptyList<TrashedThread>(), TrashedThread.list(JsonValue.parse("{}")))
    }

    @Test fun daysLeftRoundUpAndNeverReachZero() {
        val t = TrashedThread("a", "x", Instant.parse("2026-11-01T10:00:00Z"), Instant.parse("2026-12-01T10:00:00Z"), 1)
        assertEquals(30, t.daysLeft(Instant.parse("2026-11-01T10:00:00Z")))
        assertEquals(30, t.daysLeft(Instant.parse("2026-11-01T10:00:01Z")))
        assertEquals(1, t.daysLeft(Instant.parse("2026-11-30T23:00:00Z")))
        // Past due but not purged yet: still "1 day left".
        assertEquals(1, t.daysLeft(Instant.parse("2026-12-02T00:00:00Z")))
    }

    @Test fun daysLeftFallsBackToDeletedAtPlus30() {
        val t = TrashedThread("a", "x", Instant.parse("2026-11-01T10:00:00Z"), null, 1)
        assertNull(t.expiresAt)
        assertEquals(20, t.daysLeft(Instant.parse("2026-11-11T10:00:00Z")))
    }

    @Test fun labels() {
        assertEquals("1 day left", TrashedThread.daysLeftLabel(1))
        assertEquals("12 days left", TrashedThread.daysLeftLabel(12))
    }
}
