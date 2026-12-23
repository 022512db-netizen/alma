package me.yetone.alma.design

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** The keyboard stays as it was left when Alma comes back (Discord: fan). */
class KeyboardPutAwayTest {
    @Test fun putAwayWithBackThenLeft() {
        val k = KeyboardPutAway()
        assertFalse(k.step(true, true, 0))
        assertFalse(k.step(false, true, 1_000))
        assertTrue(k.step(false, false, 5_000))
        // Said once; coming back and leaving again says nothing more.
        assertFalse(k.step(false, true, 9_000))
        assertFalse(k.step(false, false, 12_000))
    }

    @Test fun leftWithItUp() {
        val k = KeyboardPutAway()
        k.step(true, true, 0)
        assertFalse(k.step(true, false, 1_000))
        assertFalse(k.step(false, false, 1_100))
        assertFalse(k.step(false, true, 5_000))
    }

    @Test fun theSystemTookItDownOnTheWayOut() {
        val k = KeyboardPutAway()
        k.step(true, true, 0)
        k.step(false, true, 1_000)
        assertFalse(k.step(false, false, 1_200))
    }

    @Test fun openedAgainBeforeLeaving() {
        val k = KeyboardPutAway()
        k.step(true, true, 0)
        k.step(false, true, 1_000)
        k.step(true, true, 2_000)
        assertFalse(k.step(true, false, 9_000))
    }

    @Test fun neverUp() {
        // A hardware keyboard: no on-screen one was there to put away.
        val k = KeyboardPutAway()
        assertFalse(k.step(false, true, 0))
        assertFalse(k.step(false, false, 9_000))
    }
}
