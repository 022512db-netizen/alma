package me.yetone.alma.artifacts

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** The Remote Browser's page moves under the finger before the computer's
 *  frame shows it, and the frames catch up without a jump. (iOS: BrowserPageScrollTests.) */
class BrowserPageScrollTest {
    /** A clock the test turns by hand: timers and display frames run when it is advanced. */
    private class Clock {
        var now = 0L
        val timers = ArrayList<Pair<Long, () -> Unit>>()
        val frames = ArrayList<(Long) -> Unit>()

        fun advance(ms: Long) {
            val end = now + ms
            while (now < end) {
                now += 16
                timers.filter { it.first <= now }.also { timers.removeAll(it.toSet()) }.forEach { it.second() }
                val due = frames.toList()
                frames.clear()
                due.forEach { it(now * 1_000_000) }
            }
        }
    }

    private val clock = Clock()

    private fun scroll() = BrowserPageScroll(
        schedule = { ms, block -> clock.timers.add(clock.now + ms to block) },
        nextFrame = { cb -> clock.frames.add(cb) },
    )

    private fun tagged(maxY: Float = 3000f) = scroll().apply {
        viewHeight = 700f
        frameShown(0, 0f)
        extent(maxY)
    }

    @Test fun anOlderComputerMovesNothingAhead() {
        val s = scroll()
        s.frameShown(null, null)
        s.send(40f)
        assertEquals(0f, s.offset)
    }

    @Test fun theFingerMovesThePageAtOnce() {
        val s = tagged()
        val a = s.send(30f)
        val b = s.send(20f)
        assertEquals(a + 1, b)
        assertEquals(50f, s.offset)
    }

    @Test fun aFrameThatShowsTheScrollsTakesTheirPlaceWithoutAJump() {
        val s = tagged()
        s.send(30f)
        val b = s.send(20f)
        s.frameShown(b - 1, 30f)
        assertEquals(20f, s.offset)
        s.frameShown(b, 50f)
        assertEquals(0f, s.offset)
    }

    @Test fun aFrameThatDisagreesEasesInsteadOfJumping() {
        val s = tagged()
        val id = s.send(50f)
        // The page only went 40: the screen's top stays, then eases to the frame.
        s.frameShown(id, 40f)
        assertEquals(10f, s.offset, 0.01f)
        clock.advance(600)
        assertEquals(0f, s.offset)
    }

    @Test fun thePageTopStretchesLikeARubberBand() {
        val s = tagged()
        s.send(-300f)
        assertTrue(s.offset < 0 && s.offset > -300)
    }

    @Test fun thePageEndHoldsAndSettlesBackWhenTheFingerStops() {
        val s = tagged(maxY = 100f)
        s.send(400f)
        assertTrue(s.offset > 100 && s.offset < 400)
        clock.advance(800)
        assertEquals(100f, s.offset, 0.5f)
    }

    @Test fun anInnerScrollersFrameIsShownAsItIs() {
        val s = tagged()
        val id = s.send(60f)
        s.frameShown(id, 0f)
        assertEquals(0f, s.offset)
    }

    @Test fun scrollsTakenWithoutAFrameLetGo() {
        val s = tagged()
        val id = s.send(60f)
        s.scrolled(id)
        clock.advance(600)
        assertEquals(0f, s.offset)
    }
}
