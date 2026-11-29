package me.yetone.alma.artifacts

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Test

/** Mouse mode's edge strip mirroring the computer's scrollbar (Discord:
 *  羡鱼): the thumb at the remote one's proportions, and the value a finger
 *  puts it at. The same cases as iOS's ScreenScrollStripTests. */
class ScreenScrollStripTest {
    @Test
    fun thumbIsTheVisibleShareOfTheTrack() {
        val g = ScrollThumbGeometry.of(400f, 0.25)
        assertEquals(100f, g.thumb, 0.001f)
        assertEquals(300f, g.travel, 0.001f)
    }

    @Test
    fun thumbNeverShorterThanAFingertipNorLongerThanTheTrack() {
        assertEquals(ScrollThumbGeometry.MIN_THUMB, ScrollThumbGeometry.of(400f, 0.01).thumb, 0.001f)
        assertEquals(20f, ScrollThumbGeometry.of(20f, 0.5).thumb, 0.001f)
        assertEquals(400f * ScrollThumbGeometry.UNKNOWN_SHARE, ScrollThumbGeometry.of(400f, null).thumb, 0.001f)
    }

    @Test
    fun topFollowsTheValueAcrossTheTravel() {
        val g = ScrollThumbGeometry.of(400f, 0.25)
        assertEquals(0f, g.top(0.0), 0.001f)
        assertEquals(150f, g.top(0.5), 0.001f)
        assertEquals(300f, g.top(1.0), 0.001f)
        assertEquals(300f, g.top(2.0), 0.001f)
    }

    @Test
    fun valueForTopIsTheInverse() {
        val g = ScrollThumbGeometry.of(400f, 0.25)
        for (v in listOf(0.0, 0.2, 0.5, 0.75, 1.0)) assertEquals(v, g.valueForTop(g.top(v)), 1e-6)
        assertEquals(0.0, g.valueForTop(-50f), 0.0)
        assertEquals(1.0, g.valueForTop(999f), 0.0)
        // A thumb as long as the track has nowhere to go: the top.
        assertEquals(0.0, ScrollThumbGeometry.of(20f, 0.9).valueForTop(10f), 0.0)
    }

    @Test
    fun draggingTheThumbKeepsItWhereTheFingerHolds() {
        val g = ScrollThumbGeometry.of(400f, 0.25)
        // Thumb at 0.5: 150…250. Held 30 from its top, the finger at 180.
        val grab = g.grab(180f, 0.5)
        assertEquals(30f, grab, 0.001f)
        assertEquals(0.5, g.value(180f, grab), 1e-6)
        // Down 60: the thumb's top at 210, of 300.
        assertEquals(0.7, g.value(240f, grab), 1e-6)
    }

    @Test
    fun touchingTheEmptyTrackJumpsTheThumbsMiddleThere() {
        val g = ScrollThumbGeometry.of(400f, 0.25)
        // Thumb at 0 (0…100); a touch at 350 is on the empty track.
        assertFalse(g.onThumb(350f, 0.0))
        val grab = g.grab(350f, 0.0)
        assertEquals(50f, grab, 0.001f)
        assertEquals(1.0, g.value(350f, grab), 1e-6)
        assertEquals(0.5, g.value(200f, grab), 1e-6)
    }

    @Test
    fun infoFromTheWire() {
        assertEquals(
            ScreenScrollInfo.of(0.3, 0.2),
            ScreenScrollInfo.from(JsonValue.parse("""{"type":"scroll_info","value":0.3,"visible":0.2}""")!!),
        )
        assertEquals(
            ScreenScrollInfo.of(1.0, null),
            ScreenScrollInfo.from(JsonValue.parse("""{"type":"scroll_info","value":1.4}""")!!),
        )
        assertNull(ScreenScrollInfo.from(JsonValue.parse("""{"type":"scroll_info"}""")!!))
        assertNull(ScreenScrollInfo.from(JsonValue.parse("""{"type":"scroll_info","value":0,"visible":1}""")!!))
    }
}
