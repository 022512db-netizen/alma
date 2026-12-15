package me.yetone.alma.agents

import me.yetone.alma.support.JsonValue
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

    @Test fun workspaceFolderAnchoredOverDriftedPaneCwd() {
        val parsed = HerdrSnapshot.from(
            JsonValue.parse(
                """
                {
                    "workspaces": [
                        {"workspace_id": "hc:sp1", "label": "project", "folder": "/Users/me/project", "tab_count": 1},
                        {"workspace_id": "w-legacy", "label": "legacy", "tab_count": 1}
                    ],
                    "tabs": [
                        {"tab_id": "hc:t1", "workspace_id": "hc:sp1", "number": 1},
                        {"tab_id": "t-leg", "workspace_id": "w-legacy", "number": 1}
                    ],
                    "panes": [
                        {"pane_id": "hc:p1", "tab_id": "hc:t1", "workspace_id": "hc:sp1", "cwd": "/Users/me/project/output"},
                        {"pane_id": "p-leg", "tab_id": "t-leg", "workspace_id": "w-legacy", "cwd": "/Users/me/legacy"}
                    ]
                }
                """.trimIndent()
            )!!
        )
        val sp1 = parsed.workspace("hc:sp1")!!
        assertEquals("/Users/me/project", sp1.folder)
        assertEquals("~/project", sp1.shortFolder)
        assertEquals("/Users/me/project", parsed.workspaceFolder(sp1))
        assertEquals(
            mapOf("workspace_id" to "hc:sp1", "focus" to false, "cwd" to "/Users/me/project"),
            keepWorkspaceParams(parsed, parsed.tabs[0]),
        )
        assertEquals(listOf("/Users/me/legacy", "/Users/me/project"), folders(parsed))

        val legacy = parsed.workspace("w-legacy")!!
        assertNull(legacy.folder)
        assertEquals("/Users/me/legacy", parsed.workspaceFolder(legacy))

        // Editing the workspace folder explicitly updates reported folder and new-tab default cwd.
        val edited = HerdrSnapshot.from(
            JsonValue.parse(
                """
                {
                    "workspaces": [
                        {"workspace_id": "hc:sp1", "label": "project-v2", "folder": "/Users/me/project-v2", "tab_count": 1}
                    ],
                    "tabs": [
                        {"tab_id": "hc:t1", "workspace_id": "hc:sp1", "number": 1}
                    ],
                    "panes": [
                        {"pane_id": "hc:p1", "tab_id": "hc:t1", "workspace_id": "hc:sp1", "cwd": "/Users/me/project/output"}
                    ]
                }
                """.trimIndent()
            )!!
        )
        val sp1Edited = edited.workspace("hc:sp1")!!
        assertEquals("/Users/me/project-v2", sp1Edited.folder)
        assertEquals("~/project-v2", sp1Edited.shortFolder)
        assertEquals("/Users/me/project-v2", edited.workspaceFolder(sp1Edited))
        assertEquals(
            mapOf("workspace_id" to "hc:sp1", "focus" to false, "cwd" to "/Users/me/project-v2"),
            keepWorkspaceParams(edited, edited.tabs[0]),
        )
        assertEquals(listOf("/Users/me/project-v2"), folders(edited))
    }
}
