package me.yetone.alma.artifacts

import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import kotlin.math.hypot

/** "Fit to phone screen", the chain on paper (iOS: ScreenTouchAlignTests):
 *  the room told → the display the Mac makes (desktop-native's SlVDSize) →
 *  the picture drawn → where a touch on it lands. The picture fills the
 *  room, and a finger on the Mac's corners and middle lands within 2 of its
 *  pixels, at 1× and zoomed and slid. (A Duo half folded, 2026-11-30.) */
class ScreenTouchAlignTest {
    /** desktop-native's SlVDSize: the short side twice the phone's, 720 to
     *  1200, the long one at the phone's ratio, no edge over 2048, even. */
    private fun macSize(room: Size): Size {
        val short = minOf(room.width, room.height); val long = maxOf(room.width, room.height)
        val ratio = long / short
        var s = (short * 2).coerceIn(720f, 1200f); var l = s * ratio
        if (l > 2048f) { s = 2048f / ratio; l = 2048f }
        fun even(v: Float) = maxOf(2, (v + 0.5f).toInt() and 1.inv()).toFloat()
        return if (room.width <= room.height) Size(even(s), even(l)) else Size(even(l), even(s))
    }

    /** The iOS simulators' measured containers (ScreenTouchAlignTests). */
    private val rooms = listOf(
        "Duo half folded" to Size(382f, 290f),
        "the report's room" to Size(669f, 707f),
        "Duo unfolded, keys on" to Size(466f, 336f),
        "Duo unfolded, keys off" to Size(466f, 466f),
        "phone sideways, keys on" to Size(832f, 276f),
        "phone sideways, keys off" to Size(832f, 392f),
        "tablet sideways, keys on" to Size(1376f, 678f),
        "tablet sideways, keys off" to Size(1376f, 794f),
    )

    @Test
    fun everyRoomIsFilledAndTouchesLandWithinTwoPixels() {
        for ((name, room) in rooms) {
            val mac = macSize(room)
            val aspect = ScreenPhoneFit.pictureAspect(mac, (mac.width * 2).toInt(), (mac.height * 2).toInt())
            assertEquals(name, room.width / room.height, aspect, room.width / room.height * 0.005f)
            for (zoom in listOf(PageZoom(), PageZoom(2f, Offset.Zero), PageZoom(2.5f, Offset(-room.width, -room.height * 0.8f)))) {
                val fit = screenStageFit(aspect, room)
                assertTrue("$name: fit $fit in $room", fit.width >= room.width - 1 || fit.height >= room.height - 1)
                val viewport = Size(minOf(room.width, fit.width * zoom.scale), minOf(room.height, fit.height * zoom.scale))
                var seen = 0
                val targets = listOf(Offset(0.5f, 0.5f), Offset(mac.width - 0.5f, 0.5f), Offset(0.5f, mac.height - 0.5f),
                    Offset(mac.width - 0.5f, mac.height - 0.5f), Offset(mac.width / 2, mac.height / 2)) +
                    listOf(Offset(1f, 1f), Offset(viewport.width - 1, viewport.height - 1), Offset(viewport.width / 2, viewport.height / 2)).map {
                        Offset((it.x - zoom.offset.x) / (fit.width * zoom.scale) * mac.width, (it.y - zoom.offset.y) / (fit.height * zoom.scale) * mac.height)
                    }
                for (t in targets) {
                    val box = Offset(t.x / mac.width * fit.width * zoom.scale + zoom.offset.x, t.y / mac.height * fit.height * zoom.scale + zoom.offset.y)
                    if (box.x < 0 || box.y < 0 || box.x > viewport.width || box.y > viewport.height) continue
                    seen++
                    val page = PageTouchSurface.pagePoint(box, viewport, fit, mac, zoom, perAxis = true)
                    val (fx, fy) = ScreenPhoneFit.fraction(page, mac)!!
                    val err = hypot(fx * mac.width - t.x, fy * mac.height - t.y)
                    assertTrue("$name zoom ${zoom.scale}: Mac pixel $t is ${"%.2f".format(err)} off", err <= 2.0)
                }
                assertTrue("$name zoom ${zoom.scale}: $seen points in sight", seen >= 3)
            }
        }
    }

    /** The report: a 1200×1268 status (the display the Mac's app took with
     *  it as it crashed) over the Mac's own 16:9 picture. */
    @Test
    fun aPictureOfAnotherShapeIsLaidOutAndAimedAtAsDrawn() {
        val stale = Size(1200f, 1268f)
        assertEquals(1280f / 720f, ScreenPhoneFit.pictureAspect(stale, 1280, 720), 0.0001f)
        assertEquals(1200f / 1268f, ScreenPhoneFit.pictureAspect(stale, 2400, 2534), 0.0001f)
        assertEquals(16f / 9f, ScreenPhoneFit.pictureAspect(Size.Zero, 0, 0), 0.0001f)
        val fit = screenStageFit(1280f / 720f, Size(669f, 707f))
        val corner = PageTouchSurface.pagePoint(Offset(fit.width, fit.height), fit, fit, stale, PageZoom(), perAxis = true)
        assertEquals(1.0 to 1.0, ScreenPhoneFit.fraction(corner, stale))
    }

    /** Mouse mode: a tap clicks where the pointer is, so it is drawn on the
     *  spot the Mac takes, also over a picture of another shape. */
    @Test
    fun thePointerIsDrawnWhereItClicks() {
        for ((display, aspect) in listOf(Size(1338f, 760f) to 1338f / 760f, Size(1200f, 1268f) to 1280f / 720f)) {
            val fit = screenStageFit(aspect, Size(669f, 380f))
            for (zoom in listOf(PageZoom(), PageZoom(2.5f, Offset(-300f, -200f)))) {
                val viewport = Size(minOf(669f, fit.width * zoom.scale), minOf(380f, fit.height * zoom.scale))
                for (t in listOf(Offset(0.5f, 0.5f), Offset(display.width - 0.5f, display.height - 0.5f), Offset(display.width / 2, display.height / 2))) {
                    val drawn = screenCursorSpot(t, display, fit, zoom)
                    if (drawn.x < 0 || drawn.y < 0 || drawn.x > viewport.width || drawn.y > viewport.height) continue
                    val (fx, fy) = ScreenPhoneFit.fraction(PageTouchSurface.pagePoint(drawn, viewport, fit, display, zoom, perAxis = true), display)!!
                    assertTrue("$display zoom ${zoom.scale}: $t drawn at $drawn", hypot(fx * display.width - t.x, fy * display.height - t.y) <= 2.0)
                }
            }
        }
    }

    @Test
    fun perAxisTakesEachWaysFractionOnItsOwn() {
        val box = Size(400f, 300f)
        val p = PageTouchSurface.pagePoint(Offset(200f, 150f), box, box, Size(786f, 1704f), PageZoom(), perAxis = true)
        assertEquals(393f, p.x, 0.01f)
        assertEquals(852f, p.y, 0.01f)
        val web = PageTouchSurface.pagePoint(Offset(200f, 150f), box, box, Size(800f, 5000f), PageZoom(), perAxis = false)
        assertEquals(Offset(400f, 300f), web)
    }
}
