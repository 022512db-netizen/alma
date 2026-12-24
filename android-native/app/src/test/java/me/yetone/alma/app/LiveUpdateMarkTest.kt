package me.yetone.alma.app

import me.yetone.alma.R
import org.junit.Assert.assertEquals
import org.junit.Test

class LiveUpdateMarkTest {
    @Test
    fun aBlackIslandGetsTheWhiteDrawing() {
        assertEquals(R.drawable.ic_stat_alma_live, LiveUpdate.mark("OnePlus"))
        assertEquals(R.drawable.ic_stat_alma_live, LiveUpdate.mark("Xiaomi"))
    }

    @Test
    fun aPixelsLightChipKeepsTheDarkOne() {
        assertEquals(R.drawable.ic_stat_alma, LiveUpdate.mark("Google"))
        assertEquals(R.drawable.ic_stat_alma, LiveUpdate.mark("google"))
    }
}
