package me.yetone.alma.agents

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** Alma handed work to a herdr chat in a workspace it opened, then `alma
 *  herdr close` shut the chat and the now-empty workspace. herdr listed no
 *  panes at all, and the card counted a chat closed only when herdr still
 *  listed one: it stayed "New chat" and opened "Pane closed" (Discord:
 *  Lifesign). iOS: HerdrChatGoneTests.swift. */
class HerdrChatGoneTest {
    @Test fun closedEvenWhenHerdrListsNothing() {
        // The Lifesign case: herdr up, live, and no panes at all.
        assertTrue(AgentsModel.chatGone(connected = true, live = true, herdrOnline = true, listed = false))
        assertFalse(AgentsModel.chatGone(connected = true, live = true, herdrOnline = true, listed = true))
        // Nothing to go on: the disk's snapshot, herdr down, the link down.
        assertFalse(AgentsModel.chatGone(connected = true, live = false, herdrOnline = true, listed = false))
        assertFalse(AgentsModel.chatGone(connected = true, live = true, herdrOnline = false, listed = false))
        assertFalse(AgentsModel.chatGone(connected = false, live = true, herdrOnline = true, listed = false))
    }

    /** Back from offline, the blank held is offline's: nothing reads as
     *  closed until herdr's own snapshot comes. */
    @Test fun backOnlineWaitsForHerdrsSnapshot() {
        assertTrue(AgentsModel.backOnlineBlank(wasOnline = false, held = HerdrSnapshot.empty))
        // Already online, or holding a real snapshot: it stays live.
        assertFalse(AgentsModel.backOnlineBlank(wasOnline = true, held = HerdrSnapshot.empty))
        val held = HerdrSnapshot.from(
            JsonValue.of(
                "workspaces" to JsonValue.Arr(listOf(JsonValue.of("workspace_id" to "w1", "label" to "alma"))),
                "tabs" to JsonValue.Arr(listOf(JsonValue.of("tab_id" to "t1", "workspace_id" to "w1"))),
                "panes" to JsonValue.Arr(listOf(JsonValue.of("pane_id" to "w1:p2", "workspace_id" to "w1", "tab_id" to "t1"))),
            ),
        )
        assertFalse(AgentsModel.backOnlineBlank(wasOnline = false, held = held))
    }

    /** A tapped alert calls its chat closed only on a snapshot sent after
     *  it: an older one may be a dead link's, from before the chat began. */
    @Test fun anAlertNeedsASnapshotFromAfterIt() {
        val alert = 1_000_000L
        assertTrue(AgentsModel.chatClosed(gone = true, snapshotAt = alert + 2_000, delivered = alert))
        assertFalse(AgentsModel.chatClosed(gone = true, snapshotAt = alert - 60_000, delivered = alert))
        assertFalse(AgentsModel.chatClosed(gone = true, snapshotAt = null, delivered = alert))
        assertFalse(AgentsModel.chatClosed(gone = false, snapshotAt = alert + 2_000, delivered = alert))
    }
}
