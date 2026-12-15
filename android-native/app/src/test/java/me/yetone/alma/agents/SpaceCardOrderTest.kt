package me.yetone.alma.agents

import me.yetone.alma.support.JsonValue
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

    @Test fun pinnedWorkspacesLeadEverySortMode() {
        val snap = HerdrSnapshot.from(
            JsonValue.of(
                "workspaces" to listOf(
                    JsonValue.of("workspace_id" to "w1", "label" to "web10", "tab_count" to 1),
                    JsonValue.of("workspace_id" to "w2", "label" to "Api", "tab_count" to 1),
                    JsonValue.of("workspace_id" to "hc:w3", "label" to "web9", "tab_count" to 1),
                    JsonValue.of("workspace_id" to "w4", "label" to "web9", "tab_count" to 0),
                    JsonValue.of("workspace_id" to "w5", "label" to "docs", "tab_count" to 1),
                ),
                "tabs" to emptyList<JsonValue>(),
                "panes" to listOf(
                    JsonValue.of("pane_id" to "p1", "workspace_id" to "w1", "tab_id" to "t1", "agent" to "claude", "agent_status" to "working"),
                    JsonValue.of("pane_id" to "p2", "workspace_id" to "w2", "tab_id" to "t2", "agent" to "codex", "agent_status" to "done"),
                    JsonValue.of("pane_id" to "p3", "workspace_id" to "w4", "tab_id" to "t3", "agent" to "pi", "agent_status" to "blocked"),
                ),
            ),
        )
        assertEquals(listOf("w5", "w2", "w1", "hc:w3"), snap.workspaces(AgentSort.Herdr, listOf("w5", "w2")).map { it.id })
        assertEquals(listOf("w5", "w1", "hc:w3", "w2"), snap.workspaces(AgentSort.Status, listOf("w5", "w1")).map { it.id })
        assertEquals(listOf("w1", "hc:w3", "w2", "w5"), snap.workspaces(AgentSort.Name, listOf("w1", "w4")).map { it.id })
    }
}
