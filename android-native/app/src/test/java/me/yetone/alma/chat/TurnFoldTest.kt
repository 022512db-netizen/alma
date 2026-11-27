package me.yetone.alma.chat

import org.junit.Assert.*
import org.junit.Test

/** One tap folds or opens every activity segment of a turn (Discord: lxcontract), as iOS's TurnFoldTests. */
class TurnFoldTest {
    private val a = TurnFold.Segment("a0", waitsOnApproval = false)
    private val b = TurnFold.Segment("a4", waitsOnApproval = false)

    @Test fun onlyATurnOfTwoOrMoreSegmentsHasTheButton() {
        assertFalse(TurnFold.shows(emptyList()))
        assertFalse(TurnFold.shows(listOf(a)))
        assertTrue(TurnFold.shows(listOf(a, b)))
        assertNull(TurnFoldState().control(listOf(a), defaultOpen = false))
    }

    @Test fun aFinishedTurnOpensFoldedAndTheTapOpensItAll() {
        assertFalse(TurnFold.anyOpen(listOf(a, b), emptyMap(), defaultOpen = false))
        val open = TurnFold.toggled(listOf(a, b), emptyMap(), defaultOpen = false)
        assertEquals(mapOf("a0" to true, "a4" to true), open)
        assertTrue(TurnFold.anyOpen(listOf(a, b), open, defaultOpen = false))
    }

    @Test fun oneOpenSegmentMakesTheTapFoldThemAll() {
        assertEquals(mapOf("a0" to false, "a4" to false), TurnFold.toggled(listOf(a, b), mapOf("a4" to true), defaultOpen = false))
    }

    @Test fun whileTheTurnStreamsTheTapFoldsItsOpenRails() {
        val folded = TurnFold.toggled(listOf(a, b), emptyMap(), defaultOpen = true)
        assertEquals(mapOf("a0" to false, "a4" to false), folded)
        assertFalse(TurnFold.anyOpen(listOf(a, b), folded, defaultOpen = true))
    }

    @Test fun aSegmentWaitingOnApprovalStaysOpen() {
        val waiting = TurnFold.Segment("a4", waitsOnApproval = true)
        assertTrue(TurnFold.isOpen(waiting, mapOf("a4" to false), defaultOpen = false))
        // It can't fold, so the button still offers to open the rest.
        assertFalse(TurnFold.anyOpen(listOf(a, waiting), emptyMap(), defaultOpen = false))
    }

    @Test fun theButtonSnapsAndASegmentHeaderPutsTheMotionBack() {
        val state = TurnFoldState()
        val control = state.control(listOf(a, b), defaultOpen = false)!!
        assertFalse(control.anyOpen)
        control.toggle()
        assertTrue(state.instant)
        assertEquals(mapOf("a0" to true, "a4" to true), state.choices.toMap())
        assertTrue(state.control(listOf(a, b), defaultOpen = false)!!.anyOpen)

        state.set("a0", false)
        assertFalse(state.instant)
        assertEquals(false, state.choices["a0"])
        assertEquals(true, state.choices["a4"])
    }
}
