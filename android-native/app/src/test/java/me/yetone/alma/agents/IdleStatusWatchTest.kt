package me.yetone.alma.agents

import org.junit.Assert.*
import org.junit.Test

/** Discord (Blues): a compaction of more than a minute lost the Stop button. */
class IdleStatusWatchTest {
    private fun line(s: Int) = AgentStatusLine("Compacting conversation…", s.toDouble(), true)

    @Test fun aLongCompactionIsFollowedToItsEndAndPast() {
        val w = IdleStatusWatch(0)
        for (s in 1..240) assertTrue("after $s s", w.goesOn(line(s), s * 1_000L))
        assertTrue("the next spinner gets a moment", w.goesOn(null, 242_000))
        assertTrue(w.goesOn(line(1), 242_400))
        assertTrue(w.goesOn(null, 244_000))
        assertFalse(w.goesOn(null, 246_000))
    }

    @Test fun noSpinnerIsReadForAMoment() {
        val w = IdleStatusWatch(0)
        assertTrue(w.goesOn(null, 2_000))
        assertFalse(w.goesOn(null, 3_000))
    }

    @Test fun aStillScreenIsADeadOne() {
        val w = IdleStatusWatch(0)
        assertTrue(w.goesOn(line(12), 1_000))
        assertTrue(w.goesOn(line(12), 60_000))
        assertFalse(w.goesOn(line(12), 62_000))
    }
}
