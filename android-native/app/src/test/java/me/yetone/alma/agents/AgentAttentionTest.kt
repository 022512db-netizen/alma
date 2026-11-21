package me.yetone.alma.agents

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Test

/** The Agents list sorts like a to-do of attention: Needs You, then the
 *  agents at work, then the rest. */
class AgentAttentionTest {
    private data class S(val tab: String, val ws: String, val agent: String?, val status: String)

    private fun snapshot(statuses: List<S>): HerdrSnapshot {
        val tabs = statuses.map { JsonValue.of("tab_id" to it.tab, "workspace_id" to it.ws) }
        val panes = statuses.map {
            val p = mutableListOf<Pair<String, Any?>>("pane_id" to "p" + it.tab, "workspace_id" to it.ws, "tab_id" to it.tab, "agent_status" to it.status)
            if (it.agent != null) p += "agent" to it.agent
            JsonValue.of(*p.toTypedArray())
        }
        return HerdrSnapshot.from(
            JsonValue.of(
                "workspaces" to JsonValue.Arr(listOf(JsonValue.of("workspace_id" to "w1", "label" to "alma"), JsonValue.of("workspace_id" to "w2", "label" to "herdr"))),
                "tabs" to JsonValue.Arr(tabs), "panes" to JsonValue.Arr(panes),
            ),
        )
    }

    @Test fun splitsByAttention() {
        val snap = snapshot(
            listOf(
                S("t1", "w1", "claude", "blocked"),
                S("t2", "w1", "codex", "working"),
                S("t3", "w1", "claude", "idle"),
                S("t4", "w2", null, "working"), // a busy shell is no agent
                S("t5", "w2", "pi", "working"),
            ),
        )
        val urgent = snap.panes.filter { it.agentStatus == AgentStatus.Blocked }
        val (working, settled) = AgentAttention.split(snap, snap.workspaces, AgentSort.Herdr, urgent, null)
        assertEquals(listOf("t2", "t5"), working.map { it.id })
        assertEquals(listOf("t3", "t4"), settled.map { it.id })
    }

    @Test fun theOpenTabStaysWhereItWasOpened() {
        val snap = snapshot(listOf(S("t2", "w1", "codex", "done"), S("t3", "w1", "claude", "working")))
        val a = AgentAttention.split(snap, snap.workspaces, AgentSort.Herdr, emptyList(), "t2" to true)
        assertEquals(listOf("t2", "t3"), a.first.map { it.id })
        assertEquals(emptyList<String>(), a.second.map { it.id })
        val b = AgentAttention.split(snap, snap.workspaces, AgentSort.Herdr, emptyList(), "t3" to false)
        assertEquals(emptyList<String>(), b.first.map { it.id })
        assertEquals(listOf("t2", "t3"), b.second.map { it.id })
    }

    @Test fun pinnedChatsLeaveWorkingAndSettled() {
        val snap = snapshot(listOf(S("t1", "w1", "codex", "working"), S("t2", "w1", "claude", "idle"), S("t3", "w2", "claude", "idle")))
        val (working, settled) = AgentAttention.split(snap, snap.workspaces, AgentSort.Herdr, emptyList(), null, setOf("t1", "t3"))
        assertEquals(emptyList<String>(), working.map { it.id })
        assertEquals(listOf("t2"), settled.map { it.id })
    }

    @Test fun needsYouIsOneRowPerTab() {
        val snap = HerdrSnapshot.from(
            JsonValue.of(
                "workspaces" to JsonValue.Arr(listOf(JsonValue.of("workspace_id" to "w1", "label" to "alma"))),
                "tabs" to JsonValue.Arr(listOf(JsonValue.of("tab_id" to "t1", "workspace_id" to "w1"), JsonValue.of("tab_id" to "t2", "workspace_id" to "w1"))),
                "panes" to JsonValue.Arr(
                    listOf(
                        JsonValue.of("pane_id" to "a", "workspace_id" to "w1", "tab_id" to "t1", "agent" to "claude", "agent_status" to "done"),
                        JsonValue.of("pane_id" to "b", "workspace_id" to "w1", "tab_id" to "t2", "agent" to "codex", "agent_status" to "blocked"),
                        JsonValue.of("pane_id" to "c", "workspace_id" to "w1", "tab_id" to "t1", "agent" to "claude", "agent_status" to "blocked"),
                    ),
                ),
            ),
        )
        val urgent = listOf("c", "b", "a").mapNotNull { snap.pane(it) }
        val rows = AgentAttention.needsYou(snap, urgent)
        assertEquals(listOf("t1", "t2"), rows.map { it.first.id })
        assertEquals(listOf("c", "b"), rows.map { it.second.id })
        val (working, settled) = AgentAttention.split(snap, snap.workspaces, AgentSort.Herdr, urgent, null)
        assertEquals(emptyList<String>(), (working + settled).map { it.id })
    }
}
