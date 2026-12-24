package me.yetone.alma.markdown

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class GrowthTest {
    private fun Growth.pieces() = (0 until count).map { from(it) to until(it) }

    @Test fun eachStepsLettersComeUpOnTheirOwn() {
        val g = Growth()
        g.grew(4, 1_000)
        g.grew(9, 1_033)
        assertEquals(listOf(0 to 4, 4 to 9), g.pieces())
        assertTrue(g.level(0, 1_033) > g.level(1, 1_033))
        assertTrue("some of it shows at once", g.level(1, 1_033) > 0f)
        g.settle(1_000 + Growth.FADE_MS - 33)
        assertEquals(listOf(4 to 9), g.pieces())
        g.settle(1_033 + Growth.FADE_MS)
        assertEquals(0, g.count)
    }

    // A row scrolled away and back mid-reply: its words are there already.
    @Test fun whatStoodBeforeTheFirstStepDoesNotComeUpAgain() {
        val g = Growth()
        g.grew(500, 0)
        assertEquals(0, g.count)
        g.grew(520, 1_000)
        assertEquals(listOf(500 to 520), g.pieces())
    }

    @Test fun composedTwiceInAStepIsOnePiece() {
        val g = Growth()
        g.grew(4, 1_000)
        g.grew(4, 1_000)
        g.grew(6, 1_000)
        assertEquals(listOf(0 to 6), g.pieces())
    }

    // `**bo` is five letters until its end arrives, then two.
    @Test fun aTextThatGotShorterForgetsWhatIsGone() {
        val g = Growth()
        g.grew(10, 1_000)
        g.grew(16, 1_033)
        g.grew(8, 1_066)
        assertEquals(listOf(0 to 8), g.pieces())
        g.grew(12, 1_099)
        assertEquals(listOf(0 to 8, 8 to 12), g.pieces())
    }

    @Test fun moreStepsThanItKeepsDropTheOldest() {
        val g = Growth()
        for (i in 1..40) g.grew(i, 1_000L + i)
        assertEquals(40, g.until(g.count - 1))
        assertTrue(g.count <= 10)
    }
}
