package me.yetone.alma.agents

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** The games hint can be put away for a day, or turned off (X: @Orz_C). */
class GamesHintTest {
    private val now = java.time.Instant.ofEpochSecond(1_800_000_000)

    @Test fun showsByDefault() {
        assertTrue(GamesHint.shows(off = false, snoozedUntil = 0.0, now = now))
    }

    @Test fun theCrossPutsItAwayForADay() {
        val until = now.epochSecond + GamesHint.SNOOZE_SECONDS
        assertFalse(GamesHint.shows(false, until, now.plusSeconds(3600)))
        assertFalse(GamesHint.shows(false, until, now.plusSeconds(23 * 3600)))
        assertTrue(GamesHint.shows(false, until, now.plusSeconds(24 * 3600)))
    }

    @Test fun offStaysOff() {
        assertFalse(GamesHint.shows(off = true, snoozedUntil = 0.0, now = now))
    }
}
