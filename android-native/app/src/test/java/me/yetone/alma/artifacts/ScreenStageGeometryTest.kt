package me.yetone.alma.artifacts

import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** The remote screen's touch view covers the whole room, the picture's box
 *  in its middle (Discord: Been, System Settings picked from the Dock). */
class ScreenStageGeometryTest {
    /** One tall window (716×800) on a phone held sideways (915×412): the
     *  picture is an island with black either side, and a finger there is
     *  outside the box, in the box's own dp. */
    @Test
    fun tallWindowSidewaysIsAnIslandInTheRoom() {
        val room = Size(915f, 412f)
        val fit = screenStageFit(716f / 800f, room)
        assertEquals(412f, fit.height, 0.01f)
        assertEquals(412f * 716f / 800f, fit.width, 0.01f)
        val origin = screenStageOrigin(fit, room)
        assertEquals((915f - fit.width) / 2f, origin.x, 0.01f)
        assertEquals(0f, origin.y, 0.01f)
        assertTrue("most of the screen is black beside the picture", origin.x > 200f)

        assertFalse("left of the picture", pageTouchInBox(Offset(origin.x / 2f, 200f) - origin, fit))
        assertFalse("right of the picture", pageTouchInBox(Offset(900f, 200f) - origin, fit))
        val middle = Offset(915f / 2f, 206f) - origin
        assertTrue(pageTouchInBox(middle, fit))
        assertEquals(fit.width / 2f, middle.x, 0.01f)
    }

    /** A desktop filling the room's width upright: the box is centred
     *  down the room and fills it across. */
    @Test
    fun desktopUprightBoxFillsTheWidth() {
        val room = Size(412f, 700f)
        val fit = screenStageFit(1512f / 982f, room)
        val origin = screenStageOrigin(fit, room)
        assertEquals(0f, origin.x, 0.01f)
        assertEquals((700f - fit.height) / 2f, origin.y, 0.01f)
        assertTrue(pageTouchInBox(Offset(0f, 0f), fit))
        assertTrue(pageTouchInBox(Offset(fit.width, fit.height), fit))
        assertFalse(pageTouchInBox(Offset(10f, -1f), fit))
    }

    /** Zoomed to fill the room, the box is the room. */
    @Test
    fun zoomedBoxIsTheRoom() {
        val room = Size(915f, 412f)
        assertEquals(Offset.Zero, screenStageOrigin(room, room))
    }
}
