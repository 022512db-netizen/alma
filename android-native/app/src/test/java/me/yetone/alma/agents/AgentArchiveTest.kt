package me.yetone.alma.agents

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Test

/** Archived chats: GET /api/herdr/archive read into the list, and which
 *  chats can be archived. */
class AgentArchiveTest {
    private val answer = """
        {"settings":{"enabled":false,"max_tabs":4,"idle_hours":6},
         "chats":[
           {"id":"old","archived_at":1700000000000,"reason":"auto","workspace_id":"w1","workspace":"alma","folder":"/x/alma",
            "tab":"3","title":"","agent":"codex","session":"s1","cwd":null,"args":[],"last_active_at":null},
           {"id":"new","archived_at":1700000600000,"reason":"manual","workspace_id":"w2","workspace":"site","folder":null,
            "tab":"Docs","title":"Fix the footer","agent":"claude","session":"s2","cwd":"/x/site","args":["--model","opus"],"last_active_at":1699990000000},
           {"archived_at":1700000700000,"agent":"claude"}
         ]}
    """.trimIndent()

    @Test fun readsTheListNewestFirst() {
        val a = HerdrArchive.from(JsonValue.parse(answer))!!
        assertEquals(ArchiveSettings(enabled = false, maxTabs = 4, idleHours = 6.0), a.settings)
        // A chat without an id can't be reopened or forgotten: it is left out.
        assertEquals(listOf("new", "old"), a.chats.map { it.id })
        val c = a.chats[0]
        assertEquals(1_700_000_600_000L, c.archivedAt)
        assertEquals("manual", c.reason)
        assertEquals("w2", c.workspaceID)
        assertEquals("site", c.workspace)
        assertNull(c.folder)
        assertEquals("/x/site", c.cwd)
        assertEquals(listOf("--model", "opus"), c.args)
        assertEquals(1_699_990_000_000L, c.lastActiveAt)
        assertNull(a.chats[1].cwd)
        assertNull(a.chats[1].lastActiveAt)
    }

    @Test fun anAnswerThatIsNotTheArchiveIsNone() {
        assertNull(HerdrArchive.from(JsonValue.parse("""{"error":"not found"}""")))
        assertNull(HerdrArchive.from(JsonValue.parse("""{"settings":{"enabled":true}}""")))
        assertNull(HerdrArchive.from(null))
    }

    @Test fun missingSettingsTakeTheComputersDefaults() {
        assertEquals(ArchiveSettings(true, 6, 3.0), ArchiveSettings.from(JsonValue.parse("{}")))
    }

    @Test fun aRowIsNamedByItsTitleThenItsTabThenItsAgent() {
        fun chat(title: String, tab: String, agent: String = "claude") =
            ArchivedChat.from(JsonValue.of("id" to "x", "title" to title, "tab" to tab, "agent" to agent))!!
        assertEquals("Fix the footer", chat("Fix the footer", "Docs").displayName)
        assertEquals("Docs", chat("  ", "Docs").displayName)
        // herdr labels an unnamed tab with its number, which says nothing.
        assertEquals("Claude Code", chat("", "3").displayName)
        assertEquals("Codex", chat("", "Tab 2", "codex").displayName)
        assertEquals("mystery", chat("", "", "mystery").displayName)
    }

    @Test fun idleChoicesKeepAnHourSetElsewhere() {
        assertEquals(ArchiveSettings.IDLE_CHOICES, ArchiveSettings(idleHours = 3.0).idleChoices)
        assertEquals(listOf(1.0, 2.0, 3.0, 4.0, 6.0, 12.0, 24.0), ArchiveSettings(idleHours = 4.0).idleChoices)
        assertEquals("1 hour", ArchiveSettings.idleLabel(1.0))
        assertEquals("12 hours", ArchiveSettings.idleLabel(12.0))
        assertEquals("1.5 hours", ArchiveSettings.idleLabel(1.5))
    }

    @Test fun onlyAgentsWhoseSessionsOpenAgainCanBeArchived() {
        val snap = HerdrSnapshot.from(
            JsonValue.of(
                "workspaces" to JsonValue.Arr(listOf(JsonValue.of("workspace_id" to "w1", "label" to "alma"))),
                "tabs" to JsonValue.Arr(listOf("t1", "t2", "t3").map { JsonValue.of("tab_id" to it, "workspace_id" to "w1") }),
                "panes" to JsonValue.Arr(
                    listOf(
                        JsonValue.of("pane_id" to "shell", "workspace_id" to "w1", "tab_id" to "t1"),
                        JsonValue.of("pane_id" to "omp", "workspace_id" to "w1", "tab_id" to "t1", "agent" to "omp"),
                        JsonValue.of("pane_id" to "amp", "workspace_id" to "w1", "tab_id" to "t2", "agent" to "amp"),
                        JsonValue.of("pane_id" to "bare", "workspace_id" to "w1", "tab_id" to "t3"),
                    ),
                ),
            ),
        )
        assertEquals("omp", HerdrArchive.archivablePane(snap, snap.tab("t1")!!)?.id)
        assertNull(HerdrArchive.archivablePane(snap, snap.tab("t2")!!))
        assertNull(HerdrArchive.archivablePane(snap, snap.tab("t3")!!))
        assertFalse("amp" in HerdrArchive.AGENTS)
    }

    @Test fun errorsReadTheirMessage() {
        assertEquals("the agent has no session to open again", archiveError(JsonValue.parse("""{"error":{"code":"no_agent_session","message":"the agent has no session to open again"}}""")))
        assertEquals("busy", archiveError(JsonValue.parse("""{"error":{"code":"busy"}}""")))
        assertEquals("plain", archiveError(JsonValue.parse("""{"error":"plain"}""")))
        assertNull(archiveError(JsonValue.parse("""{"chat":{"id":"x"}}""")))
    }

    @Test fun groupsByWorkspace() {
        val chats = HerdrArchive.from(JsonValue.parse(answer))!!.chats
        val snap = HerdrSnapshot(workspaces = listOf(HerdrWorkspace("w2", "site", 1), HerdrWorkspace("w1", "alma", 3)))
        // Every workspace: each under its own heading, in the computer's order.
        assertEquals(listOf("site" to listOf("new"), "alma" to listOf("old")),
            archiveGroups(chats, null, snap).map { it.label to it.chats.map { c -> c.id } })
        // One workspace: only its chats.
        assertEquals(listOf("old"), archiveGroups(chats, snap.workspaces[1], snap).single().chats.map { it.id })
        // A workspace herdr no longer has: by its label, after the others.
        val gone = HerdrSnapshot(workspaces = listOf(HerdrWorkspace("w7", "alma", 0)))
        assertEquals(listOf("alma" to listOf("old"), "site" to listOf("new")),
            archiveGroups(chats, null, gone).map { it.label to it.chats.map { c -> c.id } })
        assertEquals(listOf("old"), archiveGroups(chats, gone.workspaces[0], gone).single().chats.map { it.id })
    }
}
