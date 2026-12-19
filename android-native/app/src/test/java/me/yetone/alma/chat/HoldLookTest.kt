package me.yetone.alma.chat

import androidx.compose.ui.graphics.Color
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** The hold-to-talk panel in a dark theme is no white slab (Discord: tangcuyu). */
class HoldLookTest {
    private fun Color.luma() = 0.2126f * red + 0.7152f * green + 0.0722f * blue

    @Test
    fun aDarkThemeGetsGreyPartsAndLightWords() {
        val d = HoldLook.of(true)
        assertTrue(d.dome.luma() < 0.4f)
        assertTrue(d.bubble.luma() < 0.4f)
        assertEquals(Color.White, d.ink)
        assertNotEquals(d.dome, d.domeOff)
    }

    @Test
    fun aLightThemeKeepsTheWhitePanel() {
        val l = HoldLook.of(false)
        assertEquals(Color.White.copy(alpha = 0.94f), l.dome)
        assertEquals(Color.Black, l.ink)
    }
}
