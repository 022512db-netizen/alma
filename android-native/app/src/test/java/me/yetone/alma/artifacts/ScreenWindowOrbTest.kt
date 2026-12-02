package me.yetone.alma.artifacts

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** The window orb's rules (iOS: ScreenWindowOrbTests). */
class ScreenWindowOrbTest {
    private fun w(id: Long, app: String, focused: Boolean = false) =
        ScreenWindowChoice(id, 0, app, null, "", 800, 600, null, focused, null, null)

    @Test fun frontIsTheFocusedOneOrTheFirst() {
        assertEquals(2L, ScreenWindowOrb.front(listOf(w(1, "Dock"), w(2, "Safari", true)))?.id)
        assertEquals(1L, ScreenWindowOrb.front(listOf(w(1, "Safari"), w(2, "Xcode")))?.id)
        assertNull(ScreenWindowOrb.front(emptyList()))
    }

    @Test fun previousIsTheFirstWindowOfAnotherApp() {
        val ws = listOf(w(1, "Safari", true), w(2, "Safari"), w(3, "Xcode"), w(4, "Notes"))
        assertEquals(3L, ScreenWindowOrb.previous(ws)?.id)
        assertNull(ScreenWindowOrb.previous(listOf(w(1, "Safari", true), w(2, "Safari"))))
    }

    @Test fun backAndForthBetweenTwoApps() {
        var ws = listOf(w(1, "Safari", true), w(2, "Xcode"), w(3, "Notes"))
        for (expected in listOf(2L, 1L, 2L, 1L)) {
            val prev = ScreenWindowOrb.previous(ws)!!
            assertEquals(expected, prev.id)
            ws = ScreenWindowOrb.forward(ws, prev.id)
            assertEquals(expected, ScreenWindowOrb.front(ws)?.id)
            assertEquals(listOf(expected), ws.filter { it.focused }.map { it.id })
        }
        assertEquals(3L, ws.last().id)
    }

    @Test fun droppedOrbSettlesOnTheNearerSide() {
        val (side, y) = ScreenWindowOrb.settle(120f, 350f, 400f, 700f)
        assertFalse(side)
        assertEquals(0.5, y, 0.01)
        val (side2, y2) = ScreenWindowOrb.settle(290f, -40f, 400f, 700f)
        assertTrue(side2)
        assertEquals(0.0, y2, 0.0)
        val (px, py) = ScreenWindowOrb.place(true, 0.5, 400f, 700f)
        assertEquals(400f - 23f - 8f, px, 0.01f)
        assertEquals(350f, py, 0.01f)
    }
}
