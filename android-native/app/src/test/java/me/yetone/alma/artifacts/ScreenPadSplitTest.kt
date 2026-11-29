package me.yetone.alma.artifacts

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** Mouse mode upright: the picture on top, a trackpad below it (Discord: 羡鱼). */
class ScreenPadSplitTest {
    @Test
    fun uprightPhoneGetsThePictureOnTopAndAPadBelow() {
        val s = ScreenPadSplit.make(412f, 640f, 1.6f)!!
        assertEquals(257f, s.pictureHeight, 0.01f)
        assertEquals(269f, s.padTop, 0.01f)
        assertEquals(359f, s.padHeight!!, 0.01f)
    }

    @Test
    fun noPadWhenTheRoomBelowIsTooShort() {
        assertNull(ScreenPadSplit.make(915f, 300f, 1.6f))
        // 100 + 12 + 139 + 12
        assertNull(ScreenPadSplit.make(160f, 263f, 1.6f))
        assertNotNull(ScreenPadSplit.make(160f, 264f, 1.6f))
    }

    @Test
    fun noPadWithoutAShape() {
        assertNull(ScreenPadSplit.make(412f, 640f, 0f))
        assertNull(ScreenPadSplit.make(0f, 640f, 1.6f))
    }

    @Test
    fun fittingThePhoneThePictureTakesTheRoomDownToTheLeastPad() {
        val s = ScreenPadSplit.fitted(412f, 700f, 700f)!!
        assertEquals(700f - 12f - 140f - 12f, s.pictureHeight, 0.01f)
        assertEquals(s.pictureHeight + 12f, s.padTop, 0.01f)
        assertEquals(140f, s.padHeight!!, 0.01f)
    }

    @Test
    fun fittingTheKeyboardCoversThePadNotThePicture() {
        val up = ScreenPadSplit.fitted(412f, 400f, 700f)!!
        assertEquals(ScreenPadSplit.fitted(412f, 700f, 700f)!!.pictureHeight, up.pictureHeight, 0.01f)
        assertNull(up.padHeight)
    }

    /** A pad is its least height or not there: the keys bar over a pad laid
     *  out to the bar-less room left a sliver (iOS photo, 2026-11-29). */
    @Test
    fun fittingNeverASliverOfAPad() {
        for (h in 250..700) {
            val s = ScreenPadSplit.fitted(466f, h.toFloat(), 700f)!!
            s.padHeight?.let { assertTrue(it >= ScreenPadSplit.MIN_PAD) }
        }
    }

    @Test
    fun fittingNoSplitWithoutRoom() {
        assertNull(ScreenPadSplit.fitted(412f, 250f, 250f))
        assertNull(ScreenPadSplit.fitted(20f, 700f, 700f))
    }
}
