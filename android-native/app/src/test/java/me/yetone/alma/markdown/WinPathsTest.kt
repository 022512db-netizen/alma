package me.yetone.alma.markdown

import org.commonmark.node.Node
import org.commonmark.node.Text
import org.junit.Assert.assertEquals
import org.junit.Test

/** A Windows path keeps the backslash before a punctuation mark: it read
 *  C:\Users\Administrator.config (yetone/alma-releases#959). Escapes
 *  outside a path still escape. Mirrors the desktop winpath_test.go. */
class WinPathsTest {
    private fun text(md: String): String {
        val sb = StringBuilder()
        fun walk(n: Node) {
            var c = n.firstChild
            while (c != null) { if (c is Text) sb.append(c.literal); walk(c); c = c.next }
        }
        walk(MarkdownParse.parse(md))
        return sb.toString()
    }

    @Test fun pathsKeepTheirBackslashes() {
        for (p in listOf(
            """C:\Users\Administrator\.config\alma""",
            """路径C:\用户\.config\x""",
            """D:\_build\#1\[a]""",
            """\\server\share\.git""",
            """.\scripts\.env""",
            """..\up\.env""",
            """~\.alma""",
            """%APPDATA%\.alma\x""",
        )) assertEquals(p, text(p))
        assertEquals("""C:\Users\me\.ssh""", text("""**C:\Users\me\.ssh**"""))
        assertEquals(
            """read it as "C:\Users\Administrator\.config\alma\skills\doc-read/templates/viewer.html".""",
            text("""read it as "C:\Users\Administrator\.config\alma\skills\doc-read/templates/viewer.html"."""),
        )
    }

    @Test fun escapesOutsidePathsStillEscape() {
        assertEquals("snake_case_name", text("""snake\_case\_name"""))
        assertEquals("*not bold*", text("""\*not bold\*"""))
        assertEquals("""C:\ then *x*""", text("""C:\ then \*x\*"""))
        assertEquals("abc:*x*", text("""abc:\*x\*"""))
        assertEquals("""a \ b""", text("""a \\ b"""))
        assertEquals("100%*", text("""100%\*"""))
    }

    @Test fun codeIsLeftAlone() {
        val src = "see `C:\\a\\.b`\n```\nC:\\a\\.b\n```"
        assertEquals(src, WinPaths.protect(src))
        assertEquals("plain text", WinPaths.protect("plain text"))
    }
}
