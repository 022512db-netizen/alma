package me.yetone.alma.design

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** The beat the ambient marks share (postmortem 431): however many are up,
 *  the window is drawn on the same frames. */
class AmbientTest {
    /** The frames drawn in a second on a screen of [hz], by marks that began
     *  at these frames, each sleeping after a step as its loop does. */
    private fun drawn(hz: Int, vararg marks: Pair<Ambient, Int>): List<Int> {
        val beat = AmbientBeat()
        val wake = LongArray(marks.size)
        val frames = ArrayList<Int>()
        for (f in 0 until 4 * hz) {
            val t = 1_000_000_000L + f * 1_000_000_000L / hz
            var any = false
            marks.forEachIndexed { i, (step, from) ->
                if (f < from || t < wake[i] || !beat.take(step, t)) return@forEachIndexed
                any = true
                wake[i] = t + step.restMs * 1_000_000L
            }
            if (any) frames += f
        }
        return frames.filter { it >= 2 * hz && it < 3 * hz }
    }

    @Test fun aMoveIsSixtyAndAFadeThirty() {
        for (hz in listOf(60, 120)) {
            assertEquals("a move at $hz Hz", 60, drawn(hz, Ambient.Move to 0).size)
            assertEquals("a fade at $hz Hz", 30, drawn(hz, Ambient.Fade to 0).size)
        }
        // A 90 Hz screen's frames are 11.1 ms apart: every other one, every third.
        assertEquals(45, drawn(90, Ambient.Move to 0).size)
        assertEquals(30, drawn(90, Ambient.Fade to 0).size)
    }

    @Test fun manyMarksAreDrawnOnTheSameFrames() {
        val fades = Array(8) { Ambient.Fade to it * 3 + it % 2 }
        assertEquals(30, drawn(120, *fades).size)
        assertEquals(60, drawn(120, *fades, Ambient.Move to 5, Ambient.Move to 12).size)
        assertEquals(60, drawn(120, Ambient.Move to 1, Ambient.Fade to 0, Ambient.Move to 0).size)
    }

    @Test fun stepsAreEvenlySpaced() {
        for (marks in listOf(arrayOf(Ambient.Move to 0), arrayOf(Ambient.Fade to 0, Ambient.Move to 7))) {
            val f = drawn(120, *marks)
            assertTrue(f.toString(), f.zipWithNext().all { (a, b) -> b - a == 2 })
        }
    }

    @Test fun aClockThatWentBackStartsAnew() {
        val beat = AmbientBeat()
        assertTrue(beat.take(Ambient.Fade, 9_000_000_000L))
        assertTrue(beat.take(Ambient.Fade, 16_000_000L))
        assertTrue(!beat.take(Ambient.Fade, 32_000_000L))
        assertTrue(beat.take(Ambient.Fade, 48_000_000L))
    }

    @Test fun loopsAndSwings() {
        val ms = 1_000_000L
        assertEquals(0f, ambientLoop(0, 900), 0f)
        assertEquals(0.5f, ambientLoop(450 * ms, 900), 1e-6f)
        assertEquals(0f, ambientLoop(900 * ms, 900), 1e-6f)
        assertEquals(0f, ambientSwing(0, 900), 0f)
        assertEquals(1f, ambientSwing(900 * ms, 900), 1e-6f)
        assertEquals(0.5f, ambientSwing(1350 * ms, 900), 1e-6f)
        assertEquals(0f, ambientSwing(1800 * ms, 900), 1e-6f)
    }
}
