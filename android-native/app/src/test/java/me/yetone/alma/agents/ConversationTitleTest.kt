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

    /** A pane renamed in herdr (Herdr.app's pane rename) goes by that name,
     *  over the topic herdr's summary gave it; a tab someone named still
     *  wins (X: @Orz_C). */
    @Test fun aPaneNamedInHerdrGoesByThatName() {
        val snap = HerdrSnapshot.from(
            JsonValue.of(
                "tabs" to JsonValue.Arr(
                    listOf(
                        JsonValue.of("tab_id" to "t1", "workspace_id" to "w1", "number" to 1, "label" to "1"),
                        JsonValue.of("tab_id" to "t2", "workspace_id" to "w1", "number" to 2, "label" to "release"),
                    ),
                ),
                "panes" to JsonValue.Arr(
                    listOf(
                        JsonValue.of(
                            "pane_id" to "hc:t7", "workspace_id" to "w1", "tab_id" to "t1", "agent" to "omp", "label" to " reviewer ",
                            "terminal_title_stripped" to "π refactor auth", "turn_title" to "Refactor auth",
                        ),
                        JsonValue.of("pane_id" to "hc:t8", "workspace_id" to "w1", "tab_id" to "t2", "agent" to "omp", "label" to "builder"),
                        JsonValue.of("pane_id" to "hc:t9", "workspace_id" to "w1", "tab_id" to "t1", "agent" to "omp", "label" to "  ", "turn_title" to "Refactor auth"),
                    ),
                ),
            ),
        )
        assertEquals("reviewer", snap.pane("hc:t7")!!.label)
        assertEquals(null, snap.pane("hc:t9")!!.label)
        assertEquals("reviewer", snap.name(snap.pane("hc:t7")!!))
        assertEquals("release", snap.name(snap.pane("hc:t8")!!))
        assertEquals("Refactor auth", snap.name(snap.pane("hc:t9")!!))
    }

    @Test fun sessionTitlesIncludeTurnTitlesAndSkipGenericTitles() {
        val snap = HerdrSnapshot.from(
            JsonValue.of(
                "tabs" to JsonValue.Arr(
                    listOf(
                        JsonValue.of("tab_id" to "t1", "workspace_id" to "w1", "number" to 159, "label" to ""),
                        JsonValue.of("tab_id" to "t2", "workspace_id" to "w1", "number" to 160, "label" to " 恢复重命名名称建议 "),
                    ),
                ),
                "panes" to JsonValue.Arr(
                    listOf(
                        JsonValue.of("pane_id" to "p0", "workspace_id" to "w1", "tab_id" to "t1", "terminal_title_stripped" to "zsh"),
                        JsonValue.of(
                            "pane_id" to "p1", "workspace_id" to "w1", "tab_id" to "t1", "agent" to "pi",
                            "terminal_title_stripped" to "π - alma", "turn_title" to "恢复重命名名称建议",
                        ),
                        JsonValue.of(
                            "pane_id" to "p2", "workspace_id" to "w1", "tab_id" to "t1", "agent" to "agy",
                            "terminal_title_stripped" to "agy", "turn_title" to "整理发布脚本",
                        ),
                        JsonValue.of(
                            "pane_id" to "p3", "workspace_id" to "w1", "tab_id" to "t1", "agent" to "claude",
                            "terminal_title_stripped" to "✳ Toggle 绿色配色统一", "turn_title" to "统一两个 toggle 的绿色",
                        ),
                        JsonValue.of(
                            "pane_id" to "p4", "workspace_id" to "w1", "tab_id" to "t1", "agent" to "claude",
                            "terminal_title_stripped" to "✳ Lead mode is on for this conversation…", "turn_title" to "修复更新下载",
                        ),
                        JsonValue.of(
                            "pane_id" to "p5", "workspace_id" to "w1", "tab_id" to "t2", "agent" to "pi",
                            "terminal_title_stripped" to "π - alma", "turn_title" to "恢复重命名名称建议",
                        ),
                    ),
                ),
            ),
        )
        assertEquals(
            listOf("恢复重命名名称建议", "整理发布脚本", "Toggle 绿色配色统一", "统一两个 toggle 的绿色", "修复更新下载"),
            snap.sessionTitles(snap.tab("t1")!!),
        )
        assertEquals(emptyList<String>(), snap.sessionTitles(snap.tab("t2")!!))
    }

    // `alma herdr new --title "…" "<long task>"`: the task came wrapped in a
    // `<pasted_content id="…">` tag, and the server named the turn after it.
    // A placeholder is no title: the snapshot drops it and the name falls
    // through to the tab's.
    @Test
    fun pastePlaceholderTitlesFallThrough() {
        for (s in listOf("<pasted content id=\"bb30\"", "<pasted_content id=\"bb30\">", "</pasted_content id=\"bb30\">", "<\\pasted_content id=\"bb30\">", "[Pasted text #2 +31 lines]")) {
            assertEquals(s, true, isPastePlaceholder(s))
        }
        for (s in listOf("房间聊天 DeepSeek reasoning_content 报错", "herdr 卡片标题显示 <pasted content> 占位符", "Fix pasted content parsing")) {
            assertEquals(s, false, isPastePlaceholder(s))
        }
        val snap = HerdrSnapshot.from(
            JsonValue.of(
                "tabs" to JsonValue.Arr(
                    listOf(
                        JsonValue.of("tab_id" to "t1", "workspace_id" to "w1", "number" to 1, "label" to "房间聊天 DeepSeek reasoning_content 报错"),
                        JsonValue.of("tab_id" to "t2", "workspace_id" to "w1", "number" to 2, "label" to "2"),
                    ),
                ),
                "panes" to JsonValue.Arr(
                    listOf(
                        JsonValue.of("pane_id" to "p1", "workspace_id" to "w1", "tab_id" to "t1", "agent" to "claude", "turn_title" to "<pasted content id=\"bb30\""),
                        JsonValue.of("pane_id" to "p2", "workspace_id" to "w1", "tab_id" to "t2", "agent" to "claude", "turn_title" to "<pasted content id=\"e99f\""),
                    ),
                ),
            ),
        )
        assertEquals(null, snap.pane("p1")!!.turnTitle)
        assertEquals("房间聊天 DeepSeek reasoning_content 报错", snap.name(snap.pane("p1")!!))
        assertEquals("Tab 2", snap.name(snap.pane("p2")!!))
    }
}
