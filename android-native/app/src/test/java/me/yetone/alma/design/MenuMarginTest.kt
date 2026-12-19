package me.yetone.alma.design

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * The menu's popup window is the panel plus a shadow margin; a tap in the
 * margin, just beside the menu, closes it instead of reaching nothing
 * (Discord: tangcuyu).
 */
class MenuMarginTest {
    // A 250×300 panel in a window grown by 40 on every side.
    private val w = 330
    private val h = 380
    private val m = 40

    @Test
    fun besideThePanelIsOutside() {
        assertTrue(inMenuMargin(10f, 190f, w, h, m))
        assertTrue(inMenuMargin(320f, 190f, w, h, m))
        assertTrue(inMenuMargin(165f, 5f, w, h, m))
        assertTrue(inMenuMargin(165f, 375f, w, h, m))
    }

    @Test
    fun onThePanelIsNot() {
        assertFalse(inMenuMargin(41f, 41f, w, h, m))
        assertFalse(inMenuMargin(165f, 190f, w, h, m))
        assertFalse(inMenuMargin(289f, 339f, w, h, m))
    }
}
