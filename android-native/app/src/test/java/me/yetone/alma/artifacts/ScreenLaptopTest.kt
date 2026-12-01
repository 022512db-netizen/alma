package me.yetone.alma.artifacts

import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ScreenLaptopTest {
    @Test fun duoHalfHasEverything() {
        val m = ScreenLaptopMetrics.of(669f, 450f)
        assertTrue(m.function)
        assertTrue(m.strip > 0)
        assertTrue(m.dock > 0)
        assertTrue(m.keyHeight >= 30)
        assertTrue(m.functionHeight < m.keyHeight)
        assertEquals(m.keyboardWidth, m.width(ScreenLaptopKeys.ROW_UNITS), 0.01f)
        assertTrue(m.keysHeight <= m.areaHeight + 0.01f)
        assertTrue(m.top + m.strip + m.gap + m.areaHeight + m.gap + m.dock <= 450.01f)
    }

    @Test fun shortHalfKeepsOnlyTheKeys() {
        val m = ScreenLaptopMetrics.of(852f, 170f)
        assertFalse(m.function)
        assertEquals(0f, m.strip)
        assertEquals(0f, m.dock)
        assertTrue(m.top + m.keysHeight <= 170.01f)
        assertTrue(m.keyHeight >= 26)
    }

    @Test fun wideHalfCapsTheKeyboard() {
        val m = ScreenLaptopMetrics.of(1366f, 500f)
        assertTrue(m.keyboardWidth <= ScreenLaptopKeys.ROW_UNITS * 72)
    }

    @Test fun everyRowIsAsWide() {
        for (function in listOf(false, true)) for (mac in listOf(false, true)) {
            val rows = ScreenLaptopKeys.rows(function, mac)
            for (row in rows) assertEquals(row.map { it.id }.toString(), ScreenLaptopKeys.ROW_UNITS, ScreenLaptopKeys.units(row), 0.001f)
            val ids = rows.flatten().map { it.id } + listOf(ScreenLaptopKeys.left, ScreenLaptopKeys.up, ScreenLaptopKeys.down, ScreenLaptopKeys.right).map { it.id }
            assertEquals(ids.size, ids.toSet().size)
        }
    }

    @Test fun fnTurnsKeys() {
        val one = ScreenLaptopKeys.numbers.first { it.id == "1" }
        assertEquals("1", one.name(false))
        assertEquals("f1", one.name(true))
        assertEquals("F1", one.caption(true, false))
        assertEquals("!", one.caption(false, true))
        val back = ScreenLaptopKeys.numbers.last()
        assertEquals("forwarddelete", back.name(true))
        assertEquals("delete.right", back.glyph(true))
        assertEquals("home", ScreenLaptopKeys.left.name(true))
        assertEquals(null, ScreenLaptopKeys.left.glyph(true))
        assertEquals("home", ScreenLaptopKeys.left.caption(true, false))
    }

    private val room = Size(600f, 400f)

    @Test fun zoomAboutTheMiddleStaysCentred() {
        val z = ScreenDeckZoom.zoom(PageZoom(), 2f, Offset(0.5f, 0.5f), 1.6f, room)
        val fit = screenStageFit(1.6f, room)
        val vp = Size(minOf(room.width, fit.width * 2), minOf(room.height, fit.height * 2))
        assertEquals(2f, z.scale)
        assertEquals((vp.width - fit.width * 2) / 2, z.offset.x, 0.01f)
        assertEquals((vp.height - fit.height * 2) / 2, z.offset.y, 0.01f)
    }

    @Test fun zoomAboutTheCornerKeepsIt() {
        val z = ScreenDeckZoom.zoom(PageZoom(), 3f, Offset(0f, 0f), 1.6f, room)
        assertEquals(0f, z.offset.x, 0.001f)
        assertEquals(0f, z.offset.y, 0.001f)
    }

    @Test fun zoomFloorAndCeiling() {
        assertEquals(PageZoom(), ScreenDeckZoom.zoom(PageZoom(2f, Offset(-10f, -10f)), 1.01f, Offset(0.5f, 0.5f), 1.6f, room))
        assertEquals(PageTouchSurface.maxScale, ScreenDeckZoom.zoom(PageZoom(), 9f, Offset(0.5f, 0.5f), 1.6f, room).scale)
        assertEquals(PageZoom(), ScreenDeckZoom.zoom(PageZoom(), 2f, Offset(0.5f, 0.5f), 1.6f, Size.Zero))
    }

    @Test fun fingersUpZoomIn() {
        val z = PageZoom()
        assertTrue(ScreenDeckZoom.scaleBy(z, Offset(0f, 40f), Size(600f, 375f), Size(1440f, 900f)) > 1f)
        assertTrue(ScreenDeckZoom.scaleBy(PageZoom(2f), Offset(0f, -40f), Size(600f, 375f), Size(1440f, 900f)) < 2f)
    }

    private fun choice(id: Long, app: String) =
        ScreenWindowChoice(id, id.toInt(), app, "com.$app", app, 800, 600, null, false, null, null)

    @Test fun oneWindowPerApp() {
        val all = listOf(choice(1, "Safari"), choice(2, "Safari"), choice(3, "Mail"), choice(4, "Notes"))
        assertEquals(listOf(1L, 3L), ScreenDeckZoom.apps(all, 2).map { it.id })
        assertEquals(listOf(1L, 3L, 4L), ScreenDeckZoom.apps(all, 9).map { it.id })
    }
}
