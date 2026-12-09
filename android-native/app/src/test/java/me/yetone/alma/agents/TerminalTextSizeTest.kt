package me.yetone.alma.agents

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** The terminal's text size, as iOS's TerminalTextSizeTests: Shrink to Fit
 *  stays readable, a pinch and a step stay in range, and a pinch on a fitted
 *  screen starts from the size it was fitted at (X: @Orz_C). */
class TerminalTextSizeTest {
    /** JetBrains Mono's cell is ~0.6 of the size. */
    private val perPoint = 0.6

    @Test fun fitFillsTheWidthWhenThatIsReadable() {
        val fit = TerminalTextSize.fit(60, 373.0, perPoint)
        assertEquals(373 / (60 * perPoint), fit.size, 0.001)
        assertFalse(fit.clamped)
    }

    @Test fun fitStopsAtTheFloorForAWidePane() {
        // A Mac's full-width pane, 200 columns, would be ~3.1 pt.
        val fit = TerminalTextSize.fit(200, 373.0, perPoint)
        assertEquals(TerminalTextSize.FIT_FLOOR, fit.size, 0.0)
        assertTrue("past the floor the screen pans sideways", fit.clamped)
        assertTrue(TerminalTextSize.FIT_FLOOR >= 9.0)
    }

    @Test fun fitOfANarrowPaneIsNoLargerThanTheRange() {
        val fit = TerminalTextSize.fit(10, 373.0, perPoint)
        assertEquals(TerminalTextSize.MAX, fit.size, 0.0)
        assertFalse(fit.clamped)
    }

    @Test fun fitBeforeTheWidthIsKnown() {
        assertEquals(TerminalTextSize.STANDARD, TerminalTextSize.fit(80, 0.0, perPoint).size, 0.0)
    }

    @Test fun pinchStaysInRange() {
        assertEquals(18.0, TerminalTextSize.pinched(12.0, 1.5), 0.0)
        assertEquals(TerminalTextSize.MIN, TerminalTextSize.pinched(12.0, 0.1), 0.0)
        assertEquals(TerminalTextSize.MAX, TerminalTextSize.pinched(12.0, 10.0), 0.0)
    }

    @Test fun anOlderBuildsTinySizeReadsAsTheSmallest() {
        // An older pinch could store 4 pt.
        assertEquals(TerminalTextSize.MIN, TerminalTextSize.clamped(4.0), 0.0)
        assertEquals(TerminalTextSize.STANDARD, TerminalTextSize.clamped(Double.NaN), 0.0)
    }

    @Test fun stepsGoAWholePointAndStayInRange() {
        assertEquals(13.0, TerminalTextSize.stepped(12.0, 1), 0.0)
        assertEquals(11.0, TerminalTextSize.stepped(12.0, -1), 0.0)
        // A pinched size steps to the next whole point that way.
        assertEquals(13.0, TerminalTextSize.stepped(12.4, 1), 0.0)
        assertEquals(12.0, TerminalTextSize.stepped(12.4, -1), 0.0)
        assertEquals(12.0, TerminalTextSize.stepped(12.6, -1), 0.0)
        assertEquals(TerminalTextSize.MAX, TerminalTextSize.stepped(TerminalTextSize.MAX, 1), 0.0)
        assertEquals(TerminalTextSize.MIN, TerminalTextSize.stepped(TerminalTextSize.MIN, -1), 0.0)
    }

    @Test fun pinchingAFittedScreenGoesToThePanesWidthAtTheFittedSize() {
        assertEquals(TerminalWidthMode.Original to 9.0, TerminalTextSize.pinchStart(TerminalWidthMode.Fit, 14.0, 9.0))
        assertEquals(TerminalWidthMode.Reflow to 14.0, TerminalTextSize.pinchStart(TerminalWidthMode.Reflow, 14.0, 9.0))
    }
}
