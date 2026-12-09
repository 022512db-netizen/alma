package me.yetone.alma.agents

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * A phone paired with several computers was told of the same waiting agents
 * all day (X: @Orz_C): one "already announced" set for every computer, which
 * each computer's snapshot overwrote, so the next snapshot of another
 * computer announced all of its waiting agents again; and notifications
 * keyed by pane id alone, which every computer's herdr numbers alike.
 */
class AgentAlertLedgerTest {
    @Test fun eachComputerRemembersItsOwn() {
        val l = AgentAlertLedger()
        // First snapshot of each computer: what was there before.
        assertEquals(emptyList<String>(), l.fresh("mac", listOf("t1", "t2")))
        assertEquals(emptyList<String>(), l.fresh("studio", listOf("t7")))
        // Snapshots keep coming from both, nothing new: nothing to say. With
        // one shared set, each of these announced the other's again.
        repeat(5) {
            assertEquals(emptyList<String>(), l.fresh("mac", listOf("t1", "t2")))
            assertEquals(emptyList<String>(), l.fresh("studio", listOf("t7")))
        }
    }

    @Test fun theSamePaneIdOnTwoComputersIsTwoAgents() {
        val l = AgentAlertLedger()
        l.fresh("mac", listOf("t7"))
        l.fresh("studio", emptyList())
        // The Studio's own t7 starts waiting: news, though the Mac's t7 waits too.
        assertEquals(listOf("t7"), l.fresh("studio", listOf("t7")))
        assertEquals(emptyList<String>(), l.fresh("mac", listOf("t7")))
    }

    @Test fun announcedOnceUntilItStopsWaiting() {
        val l = AgentAlertLedger()
        l.fresh("mac", emptyList())
        assertEquals(listOf("t3"), l.fresh("mac", listOf("t3")))
        assertEquals(emptyList<String>(), l.fresh("mac", listOf("t3")))
        l.fresh("mac", emptyList())
        assertEquals(listOf("t3"), l.fresh("mac", listOf("t3")))
    }

    @Test fun aMeshCopyIsLeftToItsOwnComputer() {
        val l = AgentAlertLedger()
        l.fresh("mac", emptyList())
        assertEquals(listOf("hc:t3"), l.fresh("mac", listOf("hc:t3", "hc:box/t9"), skip = setOf("hc:box/t9")))
        // Remembered all the same: when its own computer goes, the copy
        // isn't news.
        assertEquals(emptyList<String>(), l.fresh("mac", listOf("hc:t3", "hc:box/t9")))
    }

    @Test fun notificationsAreKeyedByComputerOrTerminal() {
        val a = AgentAlertKeys.tag("aaaa", "t7", null)
        val b = AgentAlertKeys.tag("bbbb", "t7", null)
        assertNotEquals(a, b)
        assertNotEquals(a.hashCode(), b.hashCode())
        // Two computers' copies of one terminal replace each other.
        assertEquals(AgentAlertKeys.tag("aaaa", "hc:t7", "B|t7"), AgentAlertKeys.tag("bbbb", "hc:box/t7", "B|t7"))
        assertEquals("p:pair-1", AgentAlertKeys.computer(null, "pair-1"))
        assertEquals("aaaa", AgentAlertKeys.computer("aaaa", "pair-1"))
    }

    @Test fun aComputerSettlesOnlyItsOwnNotifications() {
        val posted = mapOf(
            AgentAlertKeys.tag("mac", "t7", null) to AgentAlertPosted("mac", "t7", null),
            AgentAlertKeys.tag("studio", "t7", null) to AgentAlertPosted("studio", "t7", null),
            AgentAlertKeys.tag("studio", "hc:t9", "B|t9") to AgentAlertPosted("studio", "hc:t9", "B|t9"),
        )
        // The Mac's t7 settled: the Studio's t7 stays up.
        assertEquals(listOf(AgentAlertKeys.tag("mac", "t7", null)), AgentAlertKeys.settled(posted, "mac", setOf("t7"), emptySet()))
        // The terminal's own computer settles it whoever announced it.
        assertEquals(listOf(AgentAlertKeys.tag("studio", "hc:t9", "B|t9")), AgentAlertKeys.settled(posted, "mac", setOf("hc:box/t9"), setOf("B|t9")))
    }

    private fun pane(id: String, terminal: String, core: String, status: String) =
        JsonValue.of("pane_id" to id, "workspace_id" to "w", "tab_id" to "tab-$id", "terminal_id" to terminal, "machine_id" to core,
            "agent" to "claude", "agent_status" to status)

    private fun model(vararg panes: JsonValue): AgentsModel =
        AgentsModel(DevHerdrFixture.Offline("fake"), CoroutineScope(Dispatchers.Unconfined)).apply {
            devShow(HerdrSnapshot.from(JsonValue.of(
                "workspaces" to listOf(JsonValue.of("workspace_id" to "w", "label" to "w")),
                "tabs" to panes.map { JsonValue.of("tab_id" to "tab-" + it["pane_id"]!!.string, "workspace_id" to "w", "label" to "") },
                "panes" to panes.toList(),
            )), live = true)
        }

    @Test fun onlyItsOwnComputerSettlesATerminalByItsKey() {
        val here = model(pane("hc:t3", "t3", "A", "working"), pane("hc:box/t9", "box/t9", "B", "working"))
        val panes = here.snapshot.panes
        assertEquals(setOf("A|t3"), AgentAlertKeys.mesh(panes))
        // Opened on the phone: the copy's terminal too.
        assertEquals(setOf("A|t3", "B|t9"), AgentAlertKeys.mesh(panes, ownOnly = false))
    }

    @Test fun theFleetsCopiesAreSkippedPerComputer() {
        val here = model(pane("hc:t3", "t3", "A", "blocked"), pane("hc:box/t9", "box/t9", "B", "blocked"))
        val studio = model(pane("hc:t9", "t9", "B", "blocked"))
        val fleet = AgentFleet(listOf(
            AgentFleet.Member("mac", "Mac mini", here, null),
            AgentFleet.Member("studio-id", "Studio", studio, "studio-id"),
        ))
        assertEquals(setOf("hc:box/t9"), AgentAlertKeys.mirroredIn(fleet.mirrored, null))
        assertTrue(AgentAlertKeys.mirroredIn(fleet.mirrored, "studio-id").isEmpty())
        // Both computers' snapshots, as the phone hears them: B's question is
        // announced once, by the Studio.
        val l = AgentAlertLedger()
        l.fresh("mac", emptyList()); l.fresh("studio", emptyList())
        val fromMac = l.fresh("mac", here.snapshot.needsYou.map { it.id }, AgentAlertKeys.mirroredIn(fleet.mirrored, null))
        val fromStudio = l.fresh("studio", studio.snapshot.needsYou.map { it.id }, AgentAlertKeys.mirroredIn(fleet.mirrored, "studio-id"))
        assertEquals(listOf("hc:t3"), fromMac)
        assertEquals(listOf("hc:t9"), fromStudio)
    }
}
