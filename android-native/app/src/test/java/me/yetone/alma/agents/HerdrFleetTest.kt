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

    // One hc mesh over several computers (X: @Orz_C)

    private class Term(val address: String, val core: String, val title: String)

    /** A computer's Herdr Core list: each terminal with the core it lives on. */
    private fun mesh(space: String, terms: List<Term>): HerdrSnapshot {
        val tabs = terms.map { JsonValue.of("tab_id" to "hc:tab-" + it.address, "workspace_id" to "hc:$space", "label" to "", "agent_status" to "working") }
        val panes = terms.map {
            JsonValue.of(
                "pane_id" to "hc:" + it.address, "workspace_id" to "hc:$space", "tab_id" to "hc:tab-" + it.address,
                "terminal_id" to it.address, "machine_id" to it.core, "terminal_title_stripped" to it.title,
                "agent" to "claude", "agent_status" to "working",
            )
        }
        return HerdrSnapshot.from(JsonValue.of(
            "workspaces" to listOf(JsonValue.of("workspace_id" to "hc:$space", "label" to space, "tab_count" to terms.size)),
            "tabs" to tabs, "panes" to panes,
        ))
    }

    private fun meshModel(snap: HerdrSnapshot, live: Boolean): AgentsModel =
        AgentsModel(DevHerdrFixture.Offline("fake"), CoroutineScope(Dispatchers.Unconfined)).apply { devShow(snap, live = live) }

    private fun pane(id: String, ws: String, tab: String, terminal: String, core: String, agent: String, status: String, vararg more: Pair<String, Any?>) =
        JsonValue.of("pane_id" to id, "workspace_id" to ws, "tab_id" to tab, "terminal_id" to terminal, "machine_id" to core,
            "agent" to agent, "agent_status" to status, *more)

    /** The computer on screen (core A, with B's t7 as box/t7 in a workspace
     *  of its own and B's t9 beside its own t3) and the Studio (core B). */
    private fun meshFleet(studioLive: Boolean = true): AgentFleet {
        val here = meshModel(HerdrSnapshot.from(JsonValue.of(
            "workspaces" to listOf(
                JsonValue.of("workspace_id" to "hc:alma", "label" to "alma", "tab_count" to 2),
                JsonValue.of("workspace_id" to "hc:box", "label" to "ml-lab", "tab_count" to 1),
            ),
            "tabs" to listOf(
                JsonValue.of("tab_id" to "hc:ta3", "workspace_id" to "hc:alma", "label" to "", "agent_status" to "working"),
                JsonValue.of("tab_id" to "hc:ta9", "workspace_id" to "hc:alma", "label" to "", "agent_status" to "blocked"),
                JsonValue.of("tab_id" to "hc:tb7", "workspace_id" to "hc:box", "label" to "", "agent_status" to "done"),
            ),
            "panes" to listOf(
                pane("hc:t3", "hc:alma", "hc:ta3", "t3", "A", "claude", "working"),
                pane("hc:box/t9", "hc:alma", "hc:ta9", "box/t9", "B", "claude", "blocked", "blocked_kind" to "ask"),
                pane("hc:box/t7", "hc:box", "hc:tb7", "box/t7", "B", "codex", "done", "terminal_title_stripped" to "Fix the build"),
            ),
        )), live = true)
        val studio = meshModel(HerdrSnapshot.from(JsonValue.of(
            "workspaces" to listOf(JsonValue.of("workspace_id" to "hc:ml", "label" to "ml-lab", "tab_count" to 2)),
            "tabs" to listOf(
                JsonValue.of("tab_id" to "hc:t7tab", "workspace_id" to "hc:ml", "label" to "", "agent_status" to "done"),
                JsonValue.of("tab_id" to "hc:t9tab", "workspace_id" to "hc:ml", "label" to "", "agent_status" to "blocked"),
            ),
            "panes" to listOf(
                pane("hc:t7", "hc:ml", "hc:t7tab", "t7", "B", "codex", "done", "terminal_title_stripped" to "Build fixed"),
                pane("hc:t9", "hc:ml", "hc:t9tab", "t9", "B", "claude", "blocked", "blocked_kind" to "ask"),
            ),
        )), live = studioLive)
        return AgentFleet(listOf(
            AgentFleet.Member("mac", "Mac mini", here, null),
            AgentFleet.Member("studio-id", "Studio", studio, "studio-id"),
        ))
    }

    @Test fun meshTerminalListedOnceByItsOwnComputer() {
        val fleet = meshFleet()
        val snap = fleet.snapshot
        assertEquals(setOf("hc:t3", HerdrScope.scoped("hc:t7", "studio-id"), HerdrScope.scoped("hc:t9", "studio-id")), snap.panes.map { it.id }.toSet())
        // The Mac's copy of B's workspace held nothing else: it goes; its
        // workspace with its own t3 stays, one tab fewer.
        assertNull(snap.workspace("hc:box"))
        assertNull(snap.tab("hc:tb7"))
        assertNull(snap.tab("hc:ta9"))
        assertEquals(1, snap.workspace("hc:alma")?.tabCount)
        assertEquals(listOf("hc:ta3"), snap.tabs(snap.workspace("hc:alma")!!).map { it.id })
        // The question waits once, on the Studio, and the finished chat is read once.
        assertEquals(listOf(HerdrScope.scoped("hc:t9", "studio-id")), fleet.needsYou.map { it.id })
        assertEquals(listOf(HerdrScope.scoped("hc:t7", "studio-id")), fleet.doneUnread.map { it.id })
    }

    @Test fun meshCopyStaysWhileItsComputerIsAway() {
        val fleet = meshFleet(studioLive = false)
        assertTrue(fleet.mirrored.isEmpty())
        assertNotNull("the Studio isn't answering: the Mac's copy is all there is", fleet.snapshot.pane("hc:box/t7"))
        assertEquals(5, fleet.snapshot.panes.size)
    }

    @Test fun meshNeedsTheCoreNotTheTitle() {
        // An older Mac sends no machine_id: nothing is taken for the same.
        val here = meshModel(mesh("alma", listOf(Term("box/t7", "", "Fix the build"))), live = true)
        val studio = meshModel(mesh("ml-lab", listOf(Term("t7", "B", "Fix the build"))), live = true)
        val fleet = AgentFleet(listOf(
            AgentFleet.Member("mac", "Mac mini", here, null),
            AgentFleet.Member("studio-id", "Studio", studio, "studio-id"),
        ))
        assertEquals(2, fleet.snapshot.panes.size)
        // Another machine's t7 (core C) is another terminal.
        val other = meshModel(mesh("alma", listOf(Term("pc/t7", "C", "Fix the build"))), live = true)
        val fleet2 = AgentFleet(listOf(
            AgentFleet.Member("mac", "Mac mini", other, null),
            AgentFleet.Member("studio-id", "Studio", studio, "studio-id"),
        ))
        assertEquals(2, fleet2.snapshot.panes.size)
        // One computer listed alone keeps every terminal.
        assertEquals(1, AgentFleet(listOf(AgentFleet.Member("mac", "Mac mini", here, null))).snapshot.panes.size)
    }
}
