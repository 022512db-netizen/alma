package me.yetone.alma.chat

import org.junit.Assert.assertEquals
import org.junit.Test

/**
 * Discord (pseudoyu): one photo message reached the Mac twice in 2 s, the
 * second dropped as a duplicate, and the field still held the words. A send
 * the Mac has not echoed is sent again only when a snapshot proves it lost,
 * and a keyboard putting the sent words back late is still caught.
 */
class SendSettleTest {
    private val t0 = 1_000_000_000L

    @Test fun snapshotFromBeforeTheMacCouldStoreItProvesNothing() {
        // The resync a foreground's reconnect starts, answered 1 s after
        // the send: the frame went out on the old link, which then dropped.
        assertEquals(SendSettle.Recheck(3_500), SendSettle.decide(t0, t0 + 1_000, t0 + 1_500, linkUp = false, checks = 0))
        // Requested before the frame was even written, the link still up.
        assertEquals(SendSettle.Keep, SendSettle.decide(t0, t0 - 2_000, t0 + 1_000, linkUp = true, checks = 0))
    }

    @Test fun aFrameOnALinkThatStayedUpIsNeverResent() {
        val late = t0 + 16_000
        assertEquals(SendSettle.Recheck(SendSettle.WATCH_MS), SendSettle.decide(t0, late, late, linkUp = true, checks = 0))
        assertEquals(SendSettle.StopWatching, SendSettle.decide(t0, late, late, linkUp = true, checks = SendSettle.MAX_CHECKS - 1))
    }

    @Test fun aLinkThatDroppedAndALateSnapshotResend() {
        val late = t0 + SendSettle.GRACE_MS
        assertEquals(SendSettle.Resend, SendSettle.decide(t0, late, late, linkUp = false, checks = 0))
    }

    @Test fun theSentWordsComingBackLateAreDropped() {
        val echo = SentEcho("看看这张图", t0)
        assertEquals("the send's own clear keeps it armed", SentEcho.Verdict.Ignore, echo.judge("", t0))
        // Two seconds on, past the old 1.5 s window.
        assertEquals(SentEcho.Verdict.Drop, echo.judge("看看这张图", t0 + 2_000))
        assertEquals(SentEcho.Verdict.Drop, echo.judge(" 看看这张图\n", t0 + 5_000))
    }

    @Test fun typingDisarmsIt() {
        val echo = SentEcho("ok", t0)
        assertEquals(SentEcho.Verdict.Disarm, echo.judge("o", t0 + 3_000))
        assertEquals("bounded", SentEcho.Verdict.Disarm, echo.judge("ok", t0 + SentEcho.WINDOW_MS + 1))
    }
}
