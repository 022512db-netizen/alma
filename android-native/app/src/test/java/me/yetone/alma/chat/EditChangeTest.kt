package me.yetone.alma.chat

import me.yetone.alma.support.JsonValue
import org.junit.Assert.*
import org.junit.Test

/**
 * An edit's tool sheet showed its raw old/new strings; it is now the
 * desktop's diff, numbered from the line the edit starts at (Discord:
 * tangcuyu).
 */
class EditChangeTest {
    private fun j(s: String) = JsonValue.parse(s)!!

    @Test fun editIsOneChangeFromItsStartLine() {
        val c = EditChange.of(
            "Edit",
            j("""{"file_path":"/a.go","old_string":"a\nb","new_string":"a\nc"}"""),
            j("""{"file_path":"/a.go","replacements":1,"start_line":42}"""),
        )!!
        assertEquals(listOf(EditChange("a\nb", "a\nc", 42)), c)
    }

    @Test fun editWithAStringResultStartsAtOne() {
        val c = EditChange.of("Edit", j("""{"old_string":"x","new_string":"y"}"""), j(""""done""""))!!
        assertEquals(1, c.single().start)
    }

    @Test fun writeIsAllAdded() {
        val c = EditChange.of("Write", j("""{"file_path":"/b.md","content":"hi\nthere"}"""), JsonValue.Null)!!
        assertEquals(listOf(EditChange("", "hi\nthere", 1)), c)
    }

    @Test fun multiEditIsOneChangeEach() {
        val c = EditChange.of(
            "MultiEdit",
            j("""{"file_path":"/c.ts","edits":[{"old_string":"1","new_string":"2"},{"old_string":"3","new_string":"4"}]}"""),
            JsonValue.Null,
        )!!
        assertEquals(2, c.size)
        assertEquals("4", c[1].new)
    }

    @Test fun otherToolsAndBrokenInputsStayRaw() {
        assertNull(EditChange.of("Bash", j("""{"command":"ls"}"""), JsonValue.Null))
        assertNull(EditChange.of("Edit", j("""{"old_string":"x"}"""), JsonValue.Null))
        assertNull(EditChange.of("MultiEdit", j("""{"edits":[]}"""), JsonValue.Null))
    }
}
