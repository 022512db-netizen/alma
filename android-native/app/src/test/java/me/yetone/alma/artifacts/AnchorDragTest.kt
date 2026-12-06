package me.yetone.alma.artifacts

import androidx.compose.ui.geometry.Offset
import me.yetone.alma.artifacts.AnchorDrag.Step
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** One finger held, another dragging: a drag on the computer; anything else
 *  two fingers do stays a pinch, a scroll or a tap (iOS: AnchorDragTests). */
class AnchorDragTest {
    private val a = Offset(100f, 400f)
    private val b = Offset(200f, 200f)
    private fun Offset.by(dx: Float, dy: Float = 0f) = Offset(x + dx, y + dy)

    @Test fun heldThenDraggedDrags() {
        val m = AnchorDrag()
        assertEquals(emptyList<Step>(), m.began(0, a, 0))
        assertEquals(emptyList<Step>(), m.began(1, b, 500))
        assertEquals("within the slop", emptyList<Step>(), m.moved(1, b.by(4f)))
        assertEquals(listOf(Step.Start(b), Step.Move(b.by(20f))), m.moved(1, b.by(20f)))
        assertEquals(AnchorDrag.Verdict.Dragging, m.verdict)
        assertEquals("the held finger wandering moves nothing", emptyList<Step>(), m.moved(0, a.by(30f)))
        assertEquals(listOf(Step.Move(b.by(60f, 10f))), m.moved(1, b.by(60f, 10f)))
        assertEquals(listOf(Step.MoverUp(b.by(60f, 10f))), m.ended(1, b.by(60f, 10f)))
        assertEquals(listOf(Step.AnchorUp, Step.Done), m.ended(0, a))
    }

    @Test fun fingerBackCarriesOn() {
        val m = AnchorDrag()
        m.began(0, a, 0); m.began(1, b, 300); m.moved(1, b.by(30f)); m.ended(1, b.by(30f))
        assertEquals(listOf(Step.MoverBack(b)), m.began(2, b, 1000))
        assertEquals("no slop the second time", listOf(Step.Move(b.by(1f))), m.moved(2, b.by(1f)))
        assertEquals(listOf(Step.AnchorUp), m.ended(0, a))
        assertEquals("the held finger up: over", emptyList<Step>(), m.moved(2, b.by(50f)))
        assertEquals(emptyList<Step>(), m.began(3, a, 2000))
        assertEquals(emptyList<Step>(), m.ended(3, a))
        assertEquals(listOf(Step.Done), m.ended(2, b.by(50f)))
        assertTrue(m.allUp)
    }

    @Test fun twoTogetherIsAPinch() {
        val m = AnchorDrag()
        m.began(0, a, 0); m.began(1, b, 50)
        assertEquals(AnchorDrag.Verdict.Failed, m.verdict)
        assertEquals(emptyList<Step>(), m.moved(1, b.by(40f)))
    }

    @Test fun heldFingerMovingIsNotOurs() {
        val m = AnchorDrag()
        m.began(0, a, 0); m.began(1, b, 500); m.moved(0, a.by(0f, 25f))
        assertEquals("both moving: a pinch", AnchorDrag.Verdict.Failed, m.verdict)
        assertEquals(emptyList<Step>(), m.moved(1, b.by(40f)))
    }

    @Test fun oneFingerAloneIsNotOurs() {
        val m = AnchorDrag()
        m.began(0, a, 0); m.moved(0, a.by(40f))
        assertEquals(AnchorDrag.Verdict.Failed, m.verdict)
        val tap = AnchorDrag()
        tap.began(0, a, 0)
        assertEquals(emptyList<Step>(), tap.ended(0, a))
        assertEquals(AnchorDrag.Verdict.Failed, tap.verdict)
    }

    @Test fun secondFingerTappedIsNotOurs() {
        val m = AnchorDrag()
        m.began(0, a, 0); m.began(1, b, 500)
        assertEquals(emptyList<Step>(), m.ended(1, b))
        assertEquals(AnchorDrag.Verdict.Failed, m.verdict)
    }

    @Test fun thirdFingerIsNotOurs() {
        val m = AnchorDrag()
        m.began(0, a, 0); m.began(1, b, 500); m.began(2, b.by(50f), 600)
        assertEquals(AnchorDrag.Verdict.Failed, m.verdict)
    }

    @Test fun allUpAtOnceEnds() {
        val m = AnchorDrag()
        m.began(0, a, 0); m.began(1, b, 500); m.moved(1, b.by(30f))
        assertEquals(listOf(Step.AnchorUp), m.ended(0, a))
        assertEquals(listOf(Step.Done), m.ended(1, b.by(30f)))
    }
}
