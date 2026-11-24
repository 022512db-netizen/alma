package me.yetone.alma.agents

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Test

/** A tab nobody named carries its number for a label, and PowerShell leaves
 *  its own title up; neither names the conversation (X: funnymudpee_1). */
class ConversationTitleTest {
    @Test fun aNumberLabelAndTheShellsTitleGiveWayToTheTurn() {
        val snap = HerdrSnapshot.from(
            JsonValue.of(
                "tabs" to JsonValue.Arr(
                    listOf(
                        JsonValue.of("tab_id" to "t1", "workspace_id" to "w1", "number" to 3, "label" to "3"),
                        JsonValue.of("tab_id" to "t2", "workspace_id" to "w1", "number" to 4, "label" to "Release notes"),
                    ),
                ),
                "panes" to JsonValue.Arr(
                    listOf(
                        JsonValue.of(
                            "pane_id" to "p1", "workspace_id" to "w1", "tab_id" to "t1", "agent" to "pi",
                            "terminal_title_stripped" to """C:\WINDOWS\System32\WindowsPowerShell\v1.0\powershell.exe""", "turn_title" to "修复登录页样式",
                        ),
                        JsonValue.of("pane_id" to "p2", "workspace_id" to "w1", "tab_id" to "t1", "agent" to "pi", "terminal_title_stripped" to "π - alma"),
                        JsonValue.of(
                            "pane_id" to "p3", "workspace_id" to "w1", "tab_id" to "t1", "agent" to "claude",
                            "terminal_title_stripped" to "✳ Fix the toast", "turn_title" to "Later turn",
                        ),
                        JsonValue.of("pane_id" to "p4", "workspace_id" to "w1", "tab_id" to "t2", "agent" to "pi", "turn_title" to "Something else"),
                    ),
                ),
            ),
        )
        assertEquals("修复登录页样式", snap.name(snap.pane("p1")!!))
        assertEquals("Tab 3", snap.name(snap.pane("p2")!!))
        assertEquals("Fix the toast", snap.name(snap.pane("p3")!!))
        assertEquals("Release notes", snap.name(snap.pane("p4")!!))
    }
}
