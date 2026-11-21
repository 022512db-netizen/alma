package me.yetone.alma.agents

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** The agents list's search matches every word, in any field of the row. */
class AgentSearchTest {
    @Test fun everyWordAnywhereIgnoringCaseAndAccents() {
        val f = listOf("Fix the café login", "alma")
        assertTrue(AgentSearch.matches(AgentSearch.terms("  CAFE   alma "), f))
        assertTrue(AgentSearch.matches(AgentSearch.terms("login fix"), f))
        assertFalse(AgentSearch.matches(AgentSearch.terms("login herdr"), f))
        assertTrue(AgentSearch.matches(AgentSearch.terms("   "), f))
        assertTrue(AgentSearch.matches(AgentSearch.terms("修复"), listOf("修复登录")))
    }

    @Test fun filtersTabsByTitleWorkspaceAgentAndFolder() {
        val snap = HerdrSnapshot.from(
            JsonValue.of(
                "workspaces" to JsonValue.Arr(listOf(JsonValue.of("workspace_id" to "w1", "label" to "alma"), JsonValue.of("workspace_id" to "w2", "label" to "herdr"))),
                "tabs" to JsonValue.Arr(
                    listOf(
                        JsonValue.of("tab_id" to "t1", "workspace_id" to "w1", "label" to "Search box"),
                        JsonValue.of("tab_id" to "t2", "workspace_id" to "w2", "label" to "Release notes"),
                    ),
                ),
                "panes" to JsonValue.Arr(
                    listOf(
                        JsonValue.of("pane_id" to "p1", "workspace_id" to "w1", "tab_id" to "t1", "agent" to "claude", "cwd" to "/Users/me/alma"),
                        JsonValue.of("pane_id" to "p2", "workspace_id" to "w2", "tab_id" to "t2", "agent" to "codex", "cwd" to "/Users/me/herdr/site"),
                    ),
                ),
            ),
        )
        fun ids(q: String) = AgentSearch.filter(snap, snap.tabs + snap.tabs, q).map { it.id }
        assertEquals(listOf("t1", "t2"), ids(""))
        assertEquals(listOf("t1"), ids("search"))
        assertEquals(listOf("t2"), ids("herdr"))
        assertEquals(listOf("t1"), ids("claude code"))
        assertEquals(listOf("t2"), ids("site notes"))
        assertEquals(emptyList<String>(), ids("nothing"))
    }
}
