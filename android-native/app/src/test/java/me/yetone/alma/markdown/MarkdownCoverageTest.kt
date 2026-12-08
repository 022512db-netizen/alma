package me.yetone.alma.markdown

import org.commonmark.node.HtmlInline
import org.commonmark.node.Image
import org.commonmark.node.IndentedCodeBlock
import org.commonmark.node.Link
import org.commonmark.node.Node
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** The markdown an assistant writes when asked to show every syntax it
 *  knows (X: pancraslu89217); the iOS MarkdownCoverageTests, ported. */
class MarkdownCoverageTest {
    private fun walk(n: Node, f: (Node) -> Unit) {
        var c = n.firstChild
        while (c != null) { f(c); walk(c, f); c = c.next }
    }

    @Test fun footnotesAreNumberedAndCollected() {
        val (text, notes) = Footnotes.extract("a[^n] b[^1] c[^n] d[^x]\n\n[^1]: one\n[^n]: named\n  more")
        assertEquals("a¹ b² c¹ d[^x]", text.trim('\n'))
        assertEquals("1. named more\n2. one", notes)
    }

    /** A reply written on Windows: its fence and table are blocks of their own (Discord: Taichi94). */
    @Test fun windowsLineEnds() {
        val blocks = MarkdownSplitter.split("```\r\nDELETE /api/runs/<id>\r\n```\r\n\r\n| Run | State |\r\n| --- | --- |\r\n| <id> | finished |\r\n")
        assertEquals(listOf(MdKind.Code, MdKind.Prose), blocks.map { it.kind })
        assertEquals(listOf("```\nDELETE /api/runs/<id>\n```", "| Run | State |\n| --- | --- |\n| <id> | finished |"), blocks.map { it.text })
    }

    @Test fun footnotesBecomeTheLastBlock() {
        val blocks = MarkdownSplitter.split("see[^1]\n\n[^1]: the note")
        assertEquals(listOf(MdKind.Prose, MdKind.Footnotes), blocks.map { it.kind })
        assertEquals("see¹", blocks[0].text)
        assertEquals("1. the note", blocks[1].text)
    }

    @Test fun referenceLinksResolveAcrossBlocks() {
        val blocks = MarkdownSplitter.split("see [doc][d] now\n\n[d]: https://example.com/d")
        assertEquals(1, blocks.size)
        assertEquals("see [doc][d] now\n\n[d]: https://example.com/d", blocks[0].text)
        val links = mutableListOf<String>()
        walk(MarkdownParse.parse(blocks[0].text)) { if (it is Link) links.add(it.destination) }
        assertEquals(listOf("https://example.com/d"), links)
    }

    @Test fun alertsDetailsAndMathBecomeTheirOwnBlocks() {
        val blocks = MarkdownSplitter.split(
            """
            > [!warning]
            > careful

            <details>
            <summary>More</summary>

            inside **bold**

            </details>

            $$
            x^2
            $$

            \[ y \]
            """.trimIndent(),
        )
        assertEquals(listOf(MdKind.Alert("WARNING"), MdKind.Details("More"), MdKind.Math, MdKind.Math), blocks.map { it.kind })
        assertEquals("careful", blocks[0].text)
        assertEquals("inside **bold**", blocks[1].text)
        assertEquals("x^2", blocks[2].text)
        assertEquals("y", blocks[3].text)
    }

    @Test fun aListKeepsItsIndentedParagraph() {
        val blocks = MarkdownSplitter.split("- one\n- two\n\n    still two\n\nafter")
        assertEquals(listOf("- one\n- two\n\n    still two", "after"), blocks.map { it.text })
        var code = false
        walk(MarkdownParse.parse(blocks[0].text)) { if (it is IndentedCodeBlock) code = true }
        assertFalse(code)
    }

    @Test fun inlineMathTravelsAsAnImage() {
        assertEquals("costs \$5 and \$10", MathText.rewrite("costs \$5 and \$10"))
        assertEquals("`\$y\$`", MathText.rewrite("`\$y\$`"))
        val doc = MarkdownParse.parse("E \$E=mc^2\$ and \\(a_1 + b_1\\)")
        val maths = mutableListOf<String>()
        walk(doc) { if (it is Image) MathText.latex(it.destination)?.let(maths::add) }
        assertEquals(listOf("E=mc^2", "a_1 + b_1"), maths)
    }

    /** Escaped brackets around prose are brackets, not TeX: Codex's memory
     *  citations showed as math italic (X: @Tomyu_2034). TeX stays math. */
    @Test fun escapedBracketsAroundProse() {
        for (prose in listOf("Causal probes and preservation requirements", "Storage and delivery constraints",
            "TODO", "因果探针与保存要求", "メモリの制約", "Причины и требования", "an aside in parens")) {
            assertTrue(prose, TeXProse.isProse(prose))
        }
        for (tex in listOf("x", "\\alpha", "dx dy", "sin x", "O(n log n)", "x^2 + y^2", " a = b ", "\\text{Storage and delivery}", "速度 = 距离 / 时间")) {
            assertFalse(tex, TeXProse.isProse(tex))
        }
        val cite = "MEMORY.md:48-51|note=\\[Storage and delivery constraints\\]"
        assertEquals(listOf<MdKind>(MdKind.Prose), MarkdownSplitter.split(cite).map { it.kind })
        val line = MarkdownSplitter.split("\\[Storage and delivery constraints\\]\n\nafter")
        assertEquals(listOf<MdKind>(MdKind.Prose, MdKind.Prose), line.map { it.kind })
        assertEquals("\\[Storage and delivery constraints\\]", line[0].text)
        assertEquals(listOf<MdKind>(MdKind.Math), MarkdownSplitter.split("\\[x^2 + y^2\\]").map { it.kind })
        assertEquals(listOf<MdKind>(MdKind.Math), MarkdownSplitter.split("\\[\nx^2\n\\]").map { it.kind })
        assertEquals("see \\(an aside in parens\\) here", MathText.rewrite("see \\(an aside in parens\\) here"))
        val maths = mutableListOf<String>()
        walk(MarkdownParse.parse("so \\(x\\) and \\(\\alpha\\), \\(an aside in parens\\)")) { if (it is Image) MathText.latex(it.destination)?.let(maths::add) }
        assertEquals(listOf("x", "\\alpha"), maths)
    }

    @Test fun inlineHtmlStaysInline() {
        val tags = mutableListOf<String>()
        walk(MarkdownParse.parse("<kbd>Cmd</kbd> + <kbd>K</kbd>, H<sub>2</sub>O")) { if (it is HtmlInline) tags.add(it.literal) }
        assertEquals(listOf("<kbd>", "</kbd>", "<kbd>", "</kbd>", "<sub>", "</sub>"), tags)
        assertTrue(LinkDefinitions.isDefinition("[gfm]: https://github.github.com/gfm/"))
        assertFalse(LinkDefinitions.isDefinition("[^1]: a note"))
    }
}
