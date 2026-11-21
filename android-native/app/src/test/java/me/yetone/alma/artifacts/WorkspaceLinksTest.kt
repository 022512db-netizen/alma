package me.yetone.alma.artifacts

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class WorkspaceLinksTest {
    private val root = "/Users/me/proj"

    @Test fun relativeLinksNameWorkspaceFiles() {
        assertEquals("index.html", WorkspaceLinks.relativePath("index.html", null))
        assertEquals("site/index.html", WorkspaceLinks.relativePath("./site/index.html", null))
        assertEquals("my page.html", WorkspaceLinks.relativePath("my%20page.html#top", null))
    }

    @Test fun absoluteLinksInsideTheWorkspace() {
        assertEquals("out/a.html", WorkspaceLinks.relativePath("/Users/me/proj/out/a.html", root))
        assertEquals("out/a.html", WorkspaceLinks.relativePath("file:///Users/me/proj/out/a.html", "$root/"))
        assertNull(WorkspaceLinks.relativePath("/Users/me/other/a.html", root))
        assertNull(WorkspaceLinks.relativePath("/Users/me/proj/a.html", null))
    }

    @Test fun webLinksAndEscapesStayOut() {
        assertNull(WorkspaceLinks.relativePath("https://alma.now", root))
        assertNull(WorkspaceLinks.relativePath("mailto:a@b.c", root))
        assertNull(WorkspaceLinks.relativePath("#section", root))
        assertNull(WorkspaceLinks.relativePath("../secret.txt", root))
    }
}
