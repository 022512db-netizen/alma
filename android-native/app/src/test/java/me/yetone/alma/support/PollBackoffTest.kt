package me.yetone.alma.support

import org.junit.Assert.assertEquals
import org.junit.Test

/** The lead and swarm polls: a quiet chat is read less often (X: @Neil5173). iOS: PollBackoffTests. */
class PollBackoffTest {
    @Test fun quietAnswersStretchTheWaitUpToTheCap() {
        val b = PollBackoff(2_000, 8_000)
        val waits = (0 until 8).map { b.next(false) }
        assertEquals(listOf(2_000L, 2_000L, 3_000L, 4_500L), waits.take(4))
        assertEquals(8_000L, waits.last())
        assertEquals(waits.sorted(), waits)
    }

    @Test fun aChangeStartsItOver() {
        val b = PollBackoff(2_000, 8_000)
        repeat(6) { b.next(false) }
        assertEquals(2_000L, b.next(true))
        repeat(6) { b.next(false) }
        b.reset()
        assertEquals(2_000L, b.next(false))
    }
}
