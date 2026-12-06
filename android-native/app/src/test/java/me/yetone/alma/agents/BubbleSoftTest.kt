package me.yetone.alma.agents

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** A few bubbles on a sheet are under-filled (X: @Gyteng): they take a firm
 *  hold, less with every try, and the same ones come back with a saved sheet. */
class BubbleSoftTest {
    @Test fun aboutOneInNineIsUnderFilled() {
        val n = 20_000
        val soft = (0 until n).count { k -> BubbleFilmState.isSoft((0xA1B2C3D4L xor (k.toLong() * -0x61c8864680b583ebL)) ushr 7) }
        val share = soft.toDouble() / n
        assertTrue("share $share", share in 0.08..0.14)
        assertEquals(BubbleFilmState.isSoft(12345), BubbleFilmState.isSoft(12345))
    }

    @Test fun eachTryLeavesLessAirToPushAside() {
        val first = BubbleFilmState.softNeed(0, 0f)
        assertTrue("a soft bubble gave as fast as a full one", first > 260)
        var last = first
        for (t in 1..4) {
            val need = BubbleFilmState.softNeed(t, 0f)
            assertTrue(need < last)
            last = need
        }
        assertEquals("it stops getting easier after four tries", last, BubbleFilmState.softNeed(9, 0f))
        assertTrue(BubbleFilmState.softNeed(0, 1f) <= 800)
    }
}
