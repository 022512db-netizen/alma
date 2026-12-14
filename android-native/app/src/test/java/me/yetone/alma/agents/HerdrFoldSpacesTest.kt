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

    @Test fun foldKeepsDifferentMachinesSeparate() {
        fun ws(id: String, label: String, n: Int, machine: String? = null): JsonValue {
            val entries = mutableListOf<Pair<String, Any?>>("workspace_id" to id, "label" to label, "tab_count" to n)
            if (machine != null) entries.add("machine" to machine)
            return JsonValue.of(*entries.toTypedArray())
        }
        val snap = HerdrSnapshot.from(
            JsonValue.of(
                "workspaces" to JsonValue.Arr(
                    listOf(ws("hc:a", "alma", 2), ws("hc:b", "alma", 1, "mac2"), ws("hc:c", "alma", 3, "mac2")),
                ),
            ),
        )
        assertEquals(2, snap.workspaces.size)
        assertEquals("hc:a", snap.workspaces[0].id)
        assertEquals("alma", snap.workspaces[0].title)
        assertEquals("hc:c", snap.workspaces[1].id)
        assertEquals("mac2", snap.workspaces[1].machine)
        assertEquals(4, snap.workspaces[1].tabCount)
        assertEquals("alma · mac2", snap.workspaces[1].title)
        assertEquals(true, snap.hasRemoteMachine)
    }

    @Test fun grokTrustPromptAndColonSgrAndApc() {
        val raw = "\u001B_Ga=d;\u001B\\\u001B[38:2::225:100:50;48:2::20:20:20mhello\u001B[0m"
        assertEquals("hello", ANSIText.strip(raw))
        val parsed = ANSIText.parse(raw, AnsiColors(androidx.compose.ui.graphics.Color.White, androidx.compose.ui.graphics.Color.Gray, androidx.compose.ui.graphics.Color.Black))
        assertEquals("hello", parsed.text)
        assertEquals(1, parsed.spanStyles.size)

        val screen = listOf(
            "Do you trust the contents of this directory?",
            "/private/tmp/alma",
            "Grok Build may run or modify contents in this directory,",
            "                 posing security risks.",
            "",
            "             Yes, proceed                 y",
            "             No, quit                     n",
        ).joinToString("\n")
        val p = PendingPrompt.parse(screen)!!
        assertEquals("Do you trust the contents of this directory?", p.question)
        assertEquals(listOf("Yes, proceed", "No, quit"), p.options.map { it.label })
        assertEquals(listOf(listOf("y")), p.keys("1"))
        assertEquals(listOf(listOf("n")), p.keys("2"))
    }
}
