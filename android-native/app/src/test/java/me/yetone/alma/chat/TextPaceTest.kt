package me.yetone.alma.chat

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class TextPaceTest {
    @Test fun aWholeParagraphFlowsOutWithinTheCatchUpTime() {
        val p = TextPace.Pacer()
        var shown = 0
        var t = 0.0
        while (shown < 600) {
            shown = p.next(shown, 600, 0.033)
            t += 0.033
        }
        assertTrue("took $t s", t < 0.8)
        assertTrue("not at once", t > 0.4)
    }

    @Test fun aTrickleStillMovesAtTheFloor() {
        assertEquals(1, TextPace.Pacer().next(0, 2, 0.033))
        assertEquals(1, TextPace.Pacer().next(0, 1, 0.001))
    }

    @Test fun neverPastTheText() {
        assertEquals(10, TextPace.Pacer().next(10, 10, 1.0))
        assertEquals(10, TextPace.Pacer().next(9, 10, 5.0))
    }

    @Test fun moreTextMidwayKeepsTheSpeedUp() {
        val p = TextPace.Pacer()
        var shown = p.next(0, 300, 0.033)
        val fast = p.cps
        shown = p.next(shown, 310, 0.033)
        assertTrue(p.cps >= fast)
        assertTrue(shown > 0)
    }

    @Test fun aCutStaysOffASurrogatePair() {
        val s = "a😀b"
        assertEquals(1, TextPace.safeCut(s, 2))
        assertEquals(3, TextPace.safeCut(s, 3))
    }

    @Test fun aReplyIsFeltOnce() {
        assertTrue(TextPace.feel("m-test"))
        assertEquals(false, TextPace.feel("m-test"))
    }
}
