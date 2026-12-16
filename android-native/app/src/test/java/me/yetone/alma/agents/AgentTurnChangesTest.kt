package me.yetone.alma.agents

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** A finished turn's "+N −M": read from its Edit/MultiEdit/Write calls and
 *  Codex's apply_patch, whatever agent made them. */
class AgentTurnChangesTest {
    private fun tool(id: String, name: String, vararg input: Pair<String, Any?>, done: Boolean = true, error: Boolean = false) =
        HerdrToolCall(id, name, null, input.associate { it.first to JsonValue.wrap(it.second) }, null, emptyList(), error, done)

    private fun item(id: String, kind: HerdrChatItem.Kind, text: String? = null, tool: HerdrToolCall? = null) =
        HerdrChatItem(id, kind, text, emptyList(), tool, queued = false)

    @Test
    fun editsAndWritesCountPerFile() {
        val c = AgentTurnChanges(listOf(
            tool("1", "Edit", "file_path" to "/r/a.kt", "old_string" to "x\ny", "new_string" to "x\nz\nw"),
            tool("2", "MultiEdit", "file_path" to "/r/a.kt", "edits" to listOf(mapOf("old_string" to "q", "new_string" to ""))),
            tool("3", "Write", "file_path" to "/r/b.md", "content" to "one\ntwo"),
            tool("4", "Edit", "file_path" to "/r/c", "old_string" to "a", "new_string" to "b", error = true),
            tool("5", "Edit", "file_path" to "/r/d", "old_string" to "a", "new_string" to "b", done = false),
        ))
        assertEquals(listOf("/r/a.kt", "/r/b.md"), c.files.map { it.path })
        assertEquals(2, c.files[0].changes.size)
        assertEquals(2, c.files[0].added)
        assertEquals(2, c.files[0].removed)
        assertEquals(2, c.files[1].added)
        assertEquals(4, c.added)
        assertEquals(2, c.removed)
        assertEquals("a.kt", c.files[0].name)
        assertEquals("/r", c.files[0].folder)
    }

    @Test
    fun multiFileMultiEditCountsEachFile() {
        val c = AgentTurnChanges(listOf(
            tool(
                "1",
                "MultiEdit",
                "file_path" to "/r/a.kt",
                "edits" to listOf(
                    mapOf("file_path" to "/r/a.kt", "old_string" to "a", "new_string" to "b\nc"),
                    mapOf("file_path" to "/r/b.kt", "old_string" to "x\ny", "new_string" to "z"),
                ),
            ),
        ))
        assertEquals(listOf("/r/a.kt", "/r/b.kt"), c.files.map { it.path })
        assertEquals(2, c.files[0].added)
        assertEquals(1, c.files[0].removed)
        assertEquals(1, c.files[1].added)
        assertEquals(2, c.files[1].removed)
    }

    @Test
    fun applyPatch() {
        val patch = listOf(
            "*** Begin Patch",
            "*** Update File: src/a.ts",
            "@@ function f()",
            " keep",
            "-old",
            "+new",
            "+more",
            "*** Add File: src/b.ts",
            "+hello",
            "*** End Patch",
        ).joinToString("\n")
        val c = AgentTurnChanges(listOf(tool("1", "apply_patch", "patch" to patch)))
        assertEquals(listOf("src/a.ts", "src/b.ts"), c.files.map { it.path })
        assertEquals(2, c.files[0].added)
        assertEquals(1, c.files[0].removed)
        assertEquals(1, c.files[1].added)
    }

    @Test
    fun turnEndCarriesItsOwnEdits() {
        val edit = tool("t1", "Edit", "file_path" to "/a", "old_string" to "a", "new_string" to "b")
        val items = listOf(
            item("u1", HerdrChatItem.Kind.User, "fix it"),
            item("t1", HerdrChatItem.Kind.Tool, tool = edit),
            item("a1", HerdrChatItem.Kind.Assistant, "done"),
            item("u2", HerdrChatItem.Kind.User, "thanks"),
            item("a2", HerdrChatItem.Kind.Assistant, "welcome"),
        )
        val ends = AgentTurnEnd.ends(items, working = false)
        assertEquals(listOf("t1"), ends["a1"]?.edits?.map { it.id })
        assertEquals(0, ends["a2"]?.edits?.size)
        assertNull(AgentTurnEnd.ends(items, working = true)["a2"])
    }

    /** A changed file's diff is highlighted by its name; a name with no language stays plain. */
    @Test
    fun diffLanguageByFileName() {
        assertEquals("go", me.yetone.alma.markdown.Highlighter.language("/r/internal/app/e2e_park_hits_test.go"))
        assertEquals("kotlin", me.yetone.alma.markdown.Highlighter.language("/r/app/MainActivity.kt"))
        assertEquals("typescript", me.yetone.alma.markdown.Highlighter.language("src/App.TSX"))
        assertEquals("dockerfile", me.yetone.alma.markdown.Highlighter.language("/r/Dockerfile"))
        assertEquals("", me.yetone.alma.markdown.Highlighter.language("/r/notes.txt"))
        assertEquals("", me.yetone.alma.markdown.Highlighter.language("/r/LICENSE"))
    }
}
