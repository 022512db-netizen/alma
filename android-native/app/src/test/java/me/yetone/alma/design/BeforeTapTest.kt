package me.yetone.alma.design

import androidx.compose.ui.geometry.Offset
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** A row gets what it opens ready under a finger at rest, not under one that scrolls past. */
class BeforeTapTest {
    @Test fun aFingerThatStaysIsTakenOnce() {
        val r = Resting(slop = 20f)
        r.down(Offset(100f, 100f))
        assertTrue(r.move(Offset(108f, 112f)))
        assertTrue(r.take())
        assertFalse("the lift after it asks for nothing more", r.take())
    }

    @Test fun aFingerThatSetsOffIsNot() {
        val r = Resting(slop = 20f)
        r.down(Offset(100f, 100f))
        assertTrue(r.move(Offset(100f, 118f)))
        assertFalse(r.move(Offset(100f, 121f)))
        assertFalse("back where it began, it is still a scroll", r.move(Offset(100f, 100f)))
        assertFalse(r.take())
    }

    @Test fun aTouchTakenAwayIsNot() {
        val r = Resting(slop = 20f)
        r.down(Offset.Zero)
        r.cancel()
        assertFalse(r.take())
        r.down(Offset(5f, 5f))
        assertTrue("the next touch starts over", r.take())
    }
}
