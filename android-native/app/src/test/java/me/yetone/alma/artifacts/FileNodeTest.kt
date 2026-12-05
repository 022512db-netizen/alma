package me.yetone.alma.artifacts

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Test

class FileNodeTest {
    // What /api/herdr/files answers from Alma on Windows (path.join): the
    // folders below the top level must still list their files
    // (X: @LinChristi58144).
    @Test fun windowsPathsFindNestedFolders() {
        val json = JsonValue.parse(
            """
            [{"name": "docs", "path": "docs", "type": "directory", "children": [
              {"name": "notes", "path": "docs\\notes", "type": "directory", "children": [
                {"name": "meeting.md", "path": "docs\\notes\\meeting.md", "type": "file", "size": 12},
                {"name": "todo.txt", "path": "docs\\notes\\todo.txt", "type": "file", "size": 34}]},
              {"name": "guide.md", "path": "docs\\guide.md", "type": "file"}]}]
            """
        )!!
        val files = (json.array ?: emptyList()).mapNotNull { FileNode.from(it) }
        assertEquals(listOf("notes", "guide.md"), FileNode.find("docs", files)?.children?.map { it.name })
        assertEquals(
            listOf("docs/notes/meeting.md", "docs/notes/todo.txt"),
            FileNode.find("docs/notes", files)?.children?.map { it.path },
        )
        assertEquals("todo.txt", FileNode.find("docs/notes/todo.txt", files)?.name)
    }
}
