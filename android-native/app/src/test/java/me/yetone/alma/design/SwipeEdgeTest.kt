package me.yetone.alma.design

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class SwipeEdgeTest {
    // A 1080px window with gesture navigation's ~30dp (~80px) back strips.
    private fun edge(x: Float) = startsInBackEdge(x, windowWidth = 1080f, leftEdge = 80f, rightEdge = 80f)

    @Test fun aSwipeInFromTheLeftEdgeIsTheSystemBackGesture() {
        assertTrue(edge(10f))
        assertTrue(edge(79f))
    }

    @Test fun aSwipeInFromTheRightEdgeIsTheSystemBackGestureToo() {
        assertTrue(edge(1075f))
        assertTrue(edge(1001f))
    }

    @Test fun aDragStartedInsideTheRowRevealsItsButtons() {
        assertFalse(edge(80f))
        assertFalse(edge(540f))
        assertFalse(edge(1000f))
    }

    @Test fun anUnmeasuredWindowOnlyGuardsTheLeftEdge() {
        assertFalse(startsInBackEdge(500f, windowWidth = 0f, leftEdge = 80f, rightEdge = 80f))
        assertTrue(startsInBackEdge(20f, windowWidth = 0f, leftEdge = 80f, rightEdge = 80f))
    }
}
