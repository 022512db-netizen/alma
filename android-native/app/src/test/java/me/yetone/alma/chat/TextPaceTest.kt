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

    // Discord: fan — over the relay a reply's words and its "done" came in
    // one batch, so the orb went away and the reply landed whole.
    @Test fun aReplyWatchedBeingWrittenStaysWatched() {
        assertEquals(false, TextPace.watched("m-watch"))
        TextPace.watch("m-watch")
        assertTrue(TextPace.watched("m-watch"))
    }

    @Test fun aReplyArrivingWhileThinkingIsAwaited() {
        TextPace.await("t-a")
        assertTrue(TextPace.awaited("t-a"))
        // Taken by the reply that arrived: the next row isn't.
        assertEquals(false, TextPace.awaited("t-a"))
    }

    @Test fun aReplyRightAfterTheOrbWentIsStillAwaited() {
        TextPace.await("t-b")
        TextPace.stopAwaiting("t-b", now = 1_000)
        assertTrue(TextPace.awaited("t-b", now = 1_000 + TextPace.AWAIT_GRACE_MS))
        TextPace.await("t-c")
        TextPace.stopAwaiting("t-c", now = 1_000)
        assertEquals(false, TextPace.awaited("t-c", now = 1_001 + TextPace.AWAIT_GRACE_MS))
    }

    @Test fun aChatThatNeverWaitedAwaitsNothing() {
        TextPace.stopAwaiting("t-d")
        assertEquals(false, TextPace.awaited("t-d"))
    }

    private fun append(part: Int) = MessageDelta.from(
        me.yetone.alma.support.JsonValue.parse("""{"type":"text_append","seq":1,"partIndex":$part,"text":"x"}""")!!,
    )!!

    /** The message is handed over less often only while its words are being
     *  written out, and only when words are all that is new. */
    @Test fun onlyPacedWordsWaitLonger() {
        val acc = DeltaAccumulator(ChatMessage.from(me.yetone.alma.support.JsonValue.parse(
            """{"id":"m1","threadId":"t1","message":{"role":"assistant","parts":[{"type":"reasoning","text":"Hm","state":"done"},{"type":"text","text":"So","state":"streaming"}]}}""",
        ))!!)
        assertTrue(acc.onlyWords(listOf(append(1), append(1))))
        assertEquals("thinking is not paced", false, acc.onlyWords(listOf(append(1), append(0))))
        assertEquals("a part not there yet", false, acc.onlyWords(listOf(append(2))))
        val paced = ThreadModel.coalesceMs(words = true, sinceReveal = 40)
        val plain = ThreadModel.coalesceMs(words = false, sinceReveal = 40)
        assertTrue(paced > plain)
        assertEquals("nothing was written out lately", plain, ThreadModel.coalesceMs(words = true, sinceReveal = 5_000))
        assertEquals("the clock went back", plain, ThreadModel.coalesceMs(words = true, sinceReveal = -5))
        // A hand-over always comes before the backlog runs dry.
        assertTrue(paced < TextPace.CATCH_UP_S * 1000 / 3)
    }
}
