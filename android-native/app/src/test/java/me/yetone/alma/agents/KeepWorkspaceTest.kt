package me.yetone.alma.agents

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** Closing a workspace's last tab leaves a terminal in its folder, so the
 *  workspace stays (Discord: INNOKSADK). */
class KeepWorkspaceTest {
    private fun pane(id: String, tab: String, ws: String, cwd: String?) =
        HerdrPane(id = id, workspaceID = ws, tabID = tab, cwd = cwd, agent = null, title = null, agentStatus = AgentStatus.Unknown, sessionAgent = null, sessionKind = null)

    private val snap = HerdrSnapshot(
        tabs = listOf(
            HerdrTab("t1", "w1", 1, "", AgentStatus.Unknown),
            HerdrTab("t2", "w2", 1, "", AgentStatus.Unknown),
            HerdrTab("t3", "w2", 2, "", AgentStatus.Unknown),
        ),
        panes = listOf(pane("p1", "t1", "w1", "/src/app"), pane("p2", "t2", "w2", "/src/b"), pane("p3", "t3", "w2", "/src/b")),
    )

    @Test fun lastTabKeepsItsWorkspace() {
        assertEquals(mapOf("workspace_id" to "w1", "focus" to false, "cwd" to "/src/app"), keepWorkspaceParams(snap, snap.tabs[0]))
    }

    @Test fun anotherTabLeavesItAlone() {
        assertNull(keepWorkspaceParams(snap, snap.tabs[1]))
    }
}
