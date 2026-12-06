package me.yetone.alma.threads

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** A card shown in full stays so when you come back from a chat within a
 *  minute; later it folds back (Discord: Been). */
class RevealHoldTest {
    @Test fun holdsForAMinute() {
        assertTrue(ThreadGrouping.keepsRevealed(null, 1_000))
        assertTrue(ThreadGrouping.keepsRevealed(1_000, 46_000))
        assertFalse(ThreadGrouping.keepsRevealed(1_000, 62_000))
    }
}
