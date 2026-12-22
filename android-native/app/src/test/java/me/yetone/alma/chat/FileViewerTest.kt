package me.yetone.alma.chat

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** A link to a file on the computer opens in the app (Discord: TheSiren);
 *  the cases match iOS FileLinkTests and the desktop's mxFileLinkPath. */
class FileViewerTest {
    @Test fun fileLinks() {
        val cases = mapOf(
            "/Users/me/notes/plan.md" to "/Users/me/notes/plan.md",
            "/Users/me/notes/plan.md#L12" to "/Users/me/notes/plan.md",
            "file:///Users/me/README.md#L7" to "/Users/me/README.md",
            "file:///Users/me/%E8%AE%A1%E5%88%92%20v2.md" to "/Users/me/计划 v2.md",
            "/Users/me/My%20Notes.md" to "/Users/me/My Notes.md",
            "file:///C:/work/a.md" to "C:/work/a.md",
            "/Users/me/sessions" to null,
            "https://example.com/a.md" to null,
            "alma://thread/abc" to null,
            "mailto:a@b.c" to null,
            "/api/gallery/cache/x.mp4" to null,
        )
        for ((link, want) in cases) assertEquals(link, want, FileViewer.linkPath(link))
    }

    @Test fun readsInApp() {
        assertTrue(FileViewer.isText("plan.md"))
        assertTrue(FileViewer.isMarkdown("README.MD"))
        assertTrue(FileViewer.isText("run.log"))
        assertFalse(FileViewer.isText("a.pdf"))
        assertFalse(FileViewer.isMarkdown("a.txt"))
    }
}
