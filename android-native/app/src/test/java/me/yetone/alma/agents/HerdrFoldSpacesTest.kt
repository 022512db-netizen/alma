package me.yetone.alma.agents

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Test

/** The old herdr's workspace and Herdr Core's of the same name show as one,
 *  as on the Mac, while the chats move from one to the other. */
class HerdrFoldSpacesTest {
    @Test fun sameNamedWorkspacesShowAsOne() {
        fun ws(id: String, label: String, n: Int) = JsonValue.of("workspace_id" to id, "label" to label, "tab_count" to n)
        val snap = HerdrSnapshot.from(
            JsonValue.of(
                "workspaces" to JsonValue.Arr(
                    listOf(ws("w1", "alma", 2), ws("w2", "magpie", 1), ws("hc:a", "alma", 1), ws("hc:b", "alma", 3), ws("w3", "glean", 1)),
                ),
                "tabs" to JsonValue.Arr(
                    listOf(
                        JsonValue.of("tab_id" to "t1", "workspace_id" to "w1", "label" to "old"),
                        JsonValue.of("tab_id" to "t2", "workspace_id" to "hc:a", "label" to "new"),
                        JsonValue.of("tab_id" to "t3", "workspace_id" to "w2", "label" to "other"),
                    ),
                ),
                "panes" to JsonValue.Arr(
                    listOf(
                        JsonValue.of("pane_id" to "p1", "workspace_id" to "w1", "tab_id" to "t1"),
                        JsonValue.of("pane_id" to "p2", "workspace_id" to "hc:a", "tab_id" to "t2"),
                    ),
                ),
            ),
        )
        assertEquals(listOf("hc:b", "w2", "w3"), snap.workspaces.map { it.id })
        val alma = snap.workspaces[0]
        assertEquals("alma", alma.label)
        assertEquals(6, alma.tabCount)
        assertEquals(setOf("hc:b", "w1", "hc:a"), alma.ids.toSet())
        assertEquals(listOf("t1", "t2"), snap.tabs(alma).map { it.id })
        assertEquals(listOf("hc:b", "hc:b"), snap.panes.map { it.workspaceID })
        assertEquals("hc:b", snap.workspace("w1")?.id)
    }
}
