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

    // Discord: Lifesign — links the desktop opens answered "File not found" on Android.
    private val tree = listOf("index.html", "out/report.html", "src/App.tsx", "docs/a/notes.md", "docs/b/notes.md")

    @Test fun aNameResolvesToTheOneFileItIsTheTailOf() {
        assertEquals("out/report.html", WorkspaceLinks.resolve("report.html", root, tree))
        assertEquals("out/report.html", WorkspaceLinks.resolve("./Report.HTML", root, tree))
        assertEquals("src/App.tsx", WorkspaceLinks.resolve("App.tsx:12", root, tree))
        assertEquals("src/App.tsx", WorkspaceLinks.resolve("src/App.tsx:12:3", root, tree))
        assertEquals("index.html", WorkspaceLinks.resolve("index.html#L4", root, tree))
        // Ambiguous or missing: as written, for the preview to say so.
        assertEquals("notes.md", WorkspaceLinks.resolve("notes.md", root, tree))
        assertEquals("gone.html", WorkspaceLinks.resolve("gone.html", root, tree))
        assertEquals("report.html", WorkspaceLinks.resolve("report.html", root, null))
    }

    @Test fun absolutePathsOutsideTheWorkspaceOpenAsTheComputersFiles() {
        assertEquals("out/report.html", WorkspaceLinks.resolve("/Users/me/proj/out/report.html", root, tree))
        assertEquals("/Users/me/Desktop/report.html", WorkspaceLinks.resolve("/Users/me/Desktop/report.html", root, tree))
        assertEquals("/Users/me/Desktop/my report.html", WorkspaceLinks.resolve("file:///Users/me/Desktop/my%20report.html", root, tree))
        assertEquals("/Users/me/proj/out/a.html", WorkspaceLinks.resolve("/Users/me/proj/out/a.html", null, null))
        assertEquals("C:/Users/me/out.pdf", WorkspaceLinks.resolve("file:///C:/Users/me/out.pdf", root, tree))
        assertEquals("C:/Users/me/out.pdf", WorkspaceLinks.resolve("C:\\Users\\me\\out.pdf", root, tree))
        // A folder or an API route is not a file to open.
        assertNull(WorkspaceLinks.resolve("/Users/me/Desktop", root, tree))
        assertNull(WorkspaceLinks.resolve("/Users/me/../etc/passwd.txt", root, tree))
    }

    @Test fun schemesStayOut() {
        assertNull(WorkspaceLinks.resolve("https://alma.now/a.html", root, tree))
        assertNull(WorkspaceLinks.resolve("tel:12345", root, tree))
        assertNull(WorkspaceLinks.resolve("mailto:a@b.c", root, tree))
        assertNull(WorkspaceLinks.resolve("#top", root, tree))
    }
}
