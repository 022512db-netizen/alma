package me.yetone.alma.agents

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

/** One agents list over every paired computer (X: @Orz_C): each computer's
 *  herdr numbers its own tabs and panes, so the same id on two computers
 *  must stay two agents, and every action must reach the right computer.
 *  Mirrors iOS's HerdrFleetTests. */
class HerdrFleetTest {
    private class Chat(val tab: String, val status: String, val kind: String?)

    private fun raw(chats: List<Chat>, space: String): HerdrSnapshot {
        val tabs = chats.map { JsonValue.of("tab_id" to it.tab, "workspace_id" to "w1", "label" to it.tab, "agent_status" to it.status) }
        val panes = chats.map { c ->
            val p = mutableListOf<Pair<String, Any?>>(
                "pane_id" to "p" + c.tab.drop(1), "workspace_id" to "w1", "tab_id" to c.tab,
                "agent" to "claude", "agent_status" to c.status,
            )
            if (c.kind != null) p += "blocked_kind" to c.kind
            JsonValue.of(*p.toTypedArray())
        }
        return HerdrSnapshot.from(JsonValue.of(
            "workspaces" to listOf(JsonValue.of("workspace_id" to "w1", "label" to space)),
            "tabs" to tabs, "panes" to panes,
        ))
    }

    private fun model(snap: HerdrSnapshot): AgentsModel =
        AgentsModel(DevHerdrFixture.Offline("fake"), CoroutineScope(Dispatchers.Unconfined)).apply { devShow(snap, live = false) }

    private class Fleet(val fleet: AgentFleet, val here: AgentsModel, val studio: AgentsModel)

    /** The computer on screen and a second one, both with t1/p1/w1. */
    private fun fleet(): Fleet {
        val here = model(raw(listOf(Chat("t1", "blocked", "approve"), Chat("t2", "working", null)), "alma"))
        val studio = model(raw(listOf(Chat("t1", "blocked", "ask"), Chat("t3", "done", null)), "ml-lab"))
        val fleet = AgentFleet(listOf(
            AgentFleet.Member("mac", "Mac mini", here, null),
            AgentFleet.Member("studio-id", "Studio", studio, "studio-id"),
        ))
        return Fleet(fleet, here, studio)
    }

    @Test fun scopedIdsRoundTrip() {
        assertEquals("the computer on screen keeps herdr's own ids", "p1", HerdrScope.scoped("p1", null))
        val id = HerdrScope.scoped("p1", "studio-id")
        assertNotEquals("p1", id)
        assertEquals("studio-id", HerdrScope.scopeOf(id))
        assertEquals("p1", HerdrScope.local(id))
        assertNull(HerdrScope.scopeOf("p1"))
        assertEquals("p1", HerdrScope.local("p1"))
    }

    @Test fun collidingIdsStayDistinct() {
        val snap = fleet().fleet.snapshot
        assertEquals(2, snap.workspaces.size)
        assertEquals("w1 twice is two workspaces", 2, snap.workspaces.map { it.id }.toSet().size)
        assertEquals(4, snap.tabs.map { it.id }.toSet().size)
        assertEquals(4, snap.panes.map { it.id }.toSet().size)
        val studioP1 = HerdrScope.scoped("p1", "studio-id")
        assertEquals("approve", snap.pane("p1")?.blockedKind)
        assertEquals("ask", snap.pane(studioP1)?.blockedKind)
        // A scoped pane points at its own computer's tab and workspace.
        assertEquals(HerdrScope.scoped("t1", "studio-id"), snap.pane(studioP1)?.tabID)
        assertEquals(HerdrScope.scoped("w1", "studio-id"), snap.pane(studioP1)?.workspaceID)
        assertEquals("ml-lab", snap.workspace(HerdrScope.scoped("w1", "studio-id"))?.label)
    }

    @Test fun eachIdFindsItsOwnComputer() {
        val f = fleet()
        assertSame(f.here, f.fleet.member("p1")?.model)
        assertSame(f.studio, f.fleet.member(HerdrScope.scoped("p1", "studio-id"))?.model)
        assertEquals("Studio", f.fleet.computer(HerdrScope.scoped("t1", "studio-id")))
        assertEquals("Mac mini", f.fleet.computer("t1"))
        // One computer listed: no name on the rows.
        val one = AgentFleet(listOf(AgentFleet.Member("mac", "Mac mini", f.here, null)))
        assertNull(one.computer("t1"))
        assertEquals(f.here.snapshot, one.snapshot)
    }

    @Test fun needsYouMergesEveryComputer() {
        val ids = fleet().fleet.needsYou.map { it.id }.toSet()
        assertEquals(setOf("p1", HerdrScope.scoped("p1", "studio-id")), ids)
    }

    @Test fun handledIsPerComputer() {
        val f = fleet()
        val pane = f.fleet.snapshot.pane(HerdrScope.scoped("p1", "studio-id"))
        assertNotNull(pane)
        val key = f.fleet.markHandled(pane!!)
        assertNotNull(key)
        assertEquals("studio-id", HerdrScope.scopeOf(key!!))
        assertTrue("Studio's p1 handled leaves this Mac's p1 waiting", f.here.handled.isEmpty())
        assertFalse(f.studio.handled.isEmpty())
        assertEquals(listOf("p1"), f.fleet.needsYou.map { it.id })
        f.fleet.unmarkHandled(key)
        assertTrue(f.studio.handled.isEmpty())
        assertEquals(2, f.fleet.needsYou.size)
    }

    @Test fun offlineComputerKeepsItsLastState() {
        val f = fleet().fleet
        // Neither computer answers: each is offline, its snapshot kept.
        assertTrue(f.isOffline(HerdrScope.scoped("t3", "studio-id")))
        assertEquals(AgentStatus.Done, f.snapshot.tab(HerdrScope.scoped("t3", "studio-id"))?.agentStatus)
    }
}
