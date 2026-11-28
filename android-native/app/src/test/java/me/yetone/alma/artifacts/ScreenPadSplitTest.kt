package me.yetone.alma.artifacts

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Test

/** Mouse mode upright: the picture on top, a trackpad below it (Discord: 羡鱼). */
class ScreenPadSplitTest {
    @Test
    fun uprightPhoneGetsThePictureOnTopAndAPadBelow() {
        val s = ScreenPadSplit.make(412f, 640f, 1.6f)!!
        assertEquals(257f, s.pictureHeight, 0.01f)
        assertEquals(269f, s.padTop, 0.01f)
        assertEquals(359f, s.padHeight, 0.01f)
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
}
