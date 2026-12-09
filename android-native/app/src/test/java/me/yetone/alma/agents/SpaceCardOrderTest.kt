package me.yetone.alma.agents

import org.junit.Assert.assertEquals
import org.junit.Test

/** The workspace cards' "more": opening the grid must not move a card
 *  already showing (iOS: WorkspaceCardOrderTests). */
class SpaceCardOrderTest {
    private val all = (0 until 11).map { "w$it" }

    private fun order(faces: List<String>, head: List<String>, selected: String, expanded: Boolean) =
        spaceCardOrder(faces, { it }, head, selected, expanded)

    @Test fun fewCardsShowAll() {
        val few = all.take(5)
        assertEquals(few, order(few, emptyList(), "w4", false))
    }

    @Test fun foldedLiftsTheChosenIntoTheSixthPlace() {
        assertEquals(listOf("w0", "w1", "w2", "w3", "w4", "w8"), order(all, emptyList(), "w8", false))
    }

    @Test fun openingKeepsEveryShownCardInItsPlace() {
        for (selected in all) {
            val folded = order(all, emptyList(), selected, false)
            val open = order(all, folded, selected, true)
            assertEquals("opening with $selected chosen", folded, open.take(folded.size))
            assertEquals(all.toSet(), open.toSet())
            assertEquals(all.size, open.size)
        }
    }

    @Test fun closingAgainShowsWhatWasShowing() {
        val folded = order(all, emptyList(), "w9", false)
        assertEquals(folded, order(all, folded, "w9", false))
    }

    @Test fun aWorkspaceGoneFromTheHeadIsSkipped() {
        val left = all - "w2"
        val open = order(left, listOf("w0", "w1", "w2", "w3", "w4", "w8"), "w8", true)
        assertEquals(listOf("w0", "w1", "w3", "w4", "w8"), open.take(5))
        assertEquals(left.size, open.size)
    }
}
