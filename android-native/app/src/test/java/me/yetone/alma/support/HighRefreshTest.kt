package me.yetone.alma.support

import me.yetone.alma.support.HighRefresh.Mode
import org.junit.Assert.assertEquals
import org.junit.Test

class HighRefreshTest {
    private val fhd60 = Mode(1, 1080, 2400, 60f)
    private val fhd90 = Mode(2, 1080, 2400, 90f)
    private val fhd120 = Mode(3, 1080, 2400, 120f)
    private val qhd120 = Mode(4, 1440, 3200, 120f)
    private val qhd144 = Mode(5, 1440, 3200, 144f)

    @Test fun fastestAtTheCurrentResolution() {
        assertEquals(3, HighRefresh.pick(fhd60, listOf(fhd60, fhd90, fhd120, qhd144), saving = false))
    }

    @Test fun neverChangesResolution() {
        assertEquals(5, HighRefresh.pick(qhd120, listOf(fhd60, fhd120, qhd120, qhd144), saving = false))
        assertEquals(3, HighRefresh.pick(fhd120, listOf(fhd120, qhd144), saving = false))
    }

    @Test fun batterySaverKeepsTheSystemsChoice() {
        assertEquals(0, HighRefresh.pick(fhd60, listOf(fhd60, fhd120), saving = true))
    }

    @Test fun aSixtyHertzPanelAsksForNothing() {
        assertEquals(0, HighRefresh.pick(fhd60, listOf(fhd60), saving = false))
        assertEquals(0, HighRefresh.pick(fhd60, emptyList(), saving = false))
    }
}
