package me.yetone.alma.artifacts

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** The Screen tab's frozen picture (postmortem 351), as on iOS. */
class ScreenFreezeWatchTest {
    private val t0 = 1_000_000_000L
    private fun at(s: Double) = t0 + (s * 1000).toLong()

    /** Ticks every half second from `from` to `to`; the first time it said frozen. */
    private fun run(w: ScreenFreezeWatch, from: Double, to: Double, each: (Double) -> Unit = {}): Double? {
        var first: Double? = null
        var s = from
        while (s <= to + 1e-9) {
            each(s)
            if (w.check(at(s)) != null && first == null) first = s
            s += 0.5
        }
        return first
    }

    private fun whole(s: Double) = s % 1.0 == 0.0

    @Test fun stillsFlowingAreNotAFreeze() {
        val w = ScreenFreezeWatch()
        w.reset(at(0.0))
        var seq = 0
        assertNull(run(w, 0.0, 30.0) { s ->
            seq += 1
            w.drew(seq, at(s))
            if (whole(s)) w.pulse("jpeg", seq + 1, null, at(s))
        })
        assertEquals(0, w.freezes)
    }

    @Test fun stillsSentButNotDrawnFreeze() {
        val w = ScreenFreezeWatch()
        w.reset(at(0.0))
        w.drew(10, at(0.2))
        assertEquals(3.0, run(w, 0.5, 10.0) { s -> if (whole(s)) w.pulse("jpeg", 12, null, at(s)) })
        assertEquals(ScreenFreezeWatch.Cause.NotDrawn, w.state?.cause)
        assertEquals(at(0.2), w.state?.since)
        assertEquals(6_000L, w.frozenFor(at(6.2)))
        w.drew(13, at(10.2))
        assertNull(w.check(at(10.5)))
        assertEquals(1, w.freezes)
        assertEquals(10_000L, w.worstFreeze)
    }

    @Test fun aStillScreenOverVideoIsNotAFreeze() {
        val w = ScreenFreezeWatch()
        w.reset(at(0.0))
        w.drew(null, at(0.5))
        assertNull(run(w, 1.0, 60.0) { s -> if (whole(s)) w.pulse("video", 4, 300, at(s)) })
    }

    @Test fun videoSentButNeverArrivingFreezes() {
        val w = ScreenFreezeWatch()
        w.reset(at(0.0))
        w.drew(null, at(0.5))
        var frames = 300
        val frozen = run(w, 1.0, 20.0) { s ->
            if (whole(s)) {
                if (s.toInt() % 2 == 0) frames += 60
                w.pulse("video", 4, frames, at(s))
            }
        }
        assertEquals(6.0, frozen)
        assertEquals(ScreenFreezeWatch.Cause.VideoLost, w.state?.cause)
    }

    @Test fun videoFramesArrivingClearTheCounts() {
        val w = ScreenFreezeWatch()
        w.reset(at(0.0))
        var frames = 0
        assertNull(run(w, 0.5, 30.0) { s ->
            w.drew(null, at(s))
            if (whole(s)) { frames += 30; w.pulse("video", 0, frames, at(s)) }
        })
    }

    @Test fun noPulseIsAFreezeOnlyOnASocketThatHadThem() {
        val w = ScreenFreezeWatch()
        w.reset(at(0.0))
        assertNull(run(w, 0.5, 20.0))
        w.pulse("jpeg", 0, null, at(20.0))
        assertEquals(23.5, run(w, 20.5, 30.0))
        assertEquals(ScreenFreezeWatch.Cause.Quiet, w.state?.cause)
        assertEquals(at(20.0), w.state?.since)
        w.pulse("jpeg", 0, null, at(30.2))
        assertNull(w.check(at(30.5)))
    }

    @Test fun timeAwayIsNotAFreeze() {
        val w = ScreenFreezeWatch()
        w.reset(at(0.0))
        w.drew(1, at(0.2))
        w.pulse("jpeg", 3, null, at(0.4))
        assertNull(w.check(at(0.5)))
        assertNull(w.check(at(60.5)))
        assertNull(w.check(at(61.0)))
        assertEquals(0, w.freezes)
    }

    @Test fun inputWatchStaysInertOnLegacyServer() {
        val iw = ScreenInputWatch()
        iw.noteSent(1, viaRTC = true, now = at(0.0))
        assertNull(iw.check(at(10.0)))
        assertEquals(false, iw.rtcInputBypassed)
    }

    @Test fun inputWatchDetectsDeadRTCDataChannelAndRecovers() {
        val iw = ScreenInputWatch()
        iw.noteServerSupported()
        iw.noteSent(5, viaRTC = true, now = at(1.0))
        assertNull(iw.check(at(1.5)))
        assertNull(iw.check(at(2.5)))
        assertEquals(ScreenInputWatch.Action.BypassAndRebuildRTC, iw.check(at(2.8)))
        assertEquals(true, iw.rtcInputBypassed)

        // Subsequent socket input acknowledged clears cleanly.
        iw.noteSent(6, viaRTC = false, now = at(3.0))
        iw.noteAck(6)
        assertNull(iw.check(at(8.0)))
    }

    @Test fun inputWatchDetectsDeadWebSocketAndIgnoresBackgroundGap() {
        val iw = ScreenInputWatch()
        iw.noteServerSupported()
        iw.noteSent(1, viaRTC = false, now = at(0.0))
        assertNull(iw.check(at(0.5)))
        // App suspended for 30s: grace restarts from resume, no false reconnect.
        assertNull(iw.check(at(30.5)))
        assertNull(iw.check(at(32.0)))
        assertNull(iw.check(at(33.5)))
        assertEquals(ScreenInputWatch.Action.ReconnectSocket, iw.check(at(34.0)))
    }

    /** Counts the frames surfaces put on screen, and the surfaces up (2026-12-20: frames the
     *  track received read as moving while the phone showed a stuck one). */
    @Test fun counterCountsSurfacesAndShownFrames() {
        val c = ScreenVideoCounter()
        val a = Any()
        val b = Any()
        assertEquals(0, c.surfacesUp)
        c.surface(a, true)
        c.surface(b, true)
        c.surface(a, true)
        assertEquals(2, c.surfacesUp)
        c.surface(a, false)
        assertEquals(1, c.surfacesUp)
        c.shown()
        c.shown()
        assertEquals(2, c.count)
    }
}
