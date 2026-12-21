package me.yetone.alma.personal

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

// Her thinking bubble's dots rise one after another, then rest together
// (Discord: fan).
class TypingDotsTest {
    @Test fun dotsRiseInTurn() {
        val p = TypingDots.PERIOD
        // A quarter into the first dot's hop: it is up, the third not yet.
        val t = p * TypingDots.UP / 2
        assertEquals(1f, TypingDots.lift(t, 0), 1e-4f)
        assertTrue(TypingDots.lift(t, 1) > 0f && TypingDots.lift(t, 1) < 1f)
        assertEquals(0f, TypingDots.lift(t, 2), 1e-4f)
    }

    @Test fun allRestBeforeTheNextWave() {
        val t = TypingDots.PERIOD * 0.95f
        for (i in 0 until 3) assertEquals(0f, TypingDots.lift(t, i), 1e-4f)
    }

    @Test fun repeatsEachPeriod() {
        for (i in 0 until 3) assertEquals(TypingDots.lift(0.3f, i), TypingDots.lift(0.3f + TypingDots.PERIOD * 3, i), 1e-3f)
    }
}
