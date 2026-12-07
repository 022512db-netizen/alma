package me.yetone.alma.chat

import me.yetone.alma.support.JsonValue
import me.yetone.alma.threads.foldersWithTyped
import org.junit.Assert.assertEquals
import org.junit.Test

/** A project's more folders: `additionalPaths` is a JSON-encoded array
 *  string (electron/projectFolders.ts), null or absent when it has none. */
class WorkspaceFoldersTest {
    private fun ws(json: String) = Workspace.from(JsonValue.parse(json))!!

    @Test fun additionalPathsAreRead() {
        val w = ws("""{"id":"w1","name":"api","path":"/work/api","additionalPaths":"[\"/work/web\",\"~/lib\",\"/work/web\",\"\",7]"}""")
        assertEquals(listOf("/work/web", "~/lib"), w.folders)
        assertEquals("/work/api", w.path)
    }

    @Test fun noneWhenAbsentNullOrBroken() {
        assertEquals(emptyList<String>(), ws("""{"id":"w1","name":"a","path":"/a"}""").folders)
        assertEquals(emptyList<String>(), ws("""{"id":"w1","name":"a","path":"/a","additionalPaths":null}""").folders)
        assertEquals(emptyList<String>(), ws("""{"id":"w1","name":"a","path":"/a","additionalPaths":"not json"}""").folders)
        assertEquals(emptyList<String>(), ws("""{"id":"w1","name":"a","path":"/a","additionalPaths":"{}"}""").folders)
    }

    @Test fun theCacheKeepsThem() {
        val w = ws("""{"id":"w1","name":"a","path":"/a","additionalPaths":"[\"/b\"]"}""")
        assertEquals(listOf("/b"), Workspace.from(w.cacheJSON)!!.folders)
    }

    @Test fun aFolderStillTypedIsTaken() {
        assertEquals(listOf("/a", "/b"), foldersWithTyped(listOf("/a"), "  /b "))
        assertEquals(listOf("/a"), foldersWithTyped(listOf("/a"), "/a"))
        assertEquals(listOf("/a"), foldersWithTyped(listOf("/a"), "   "))
    }
}
