package me.yetone.alma.markdown

import org.commonmark.ext.gfm.tables.TableBlock
import org.commonmark.ext.gfm.tables.TableCell
import org.commonmark.ext.gfm.tables.TableRow
import org.commonmark.node.Node
import org.commonmark.node.Paragraph
import org.commonmark.node.Text
import org.junit.Assert.*
import org.junit.Test

class MarkdownTableTest {
    private fun walk(n: Node, f: (Node) -> Unit) {
        var c = n.firstChild
        while (c != null) { f(c); walk(c, f); c = c.next }
    }

    private fun tables(md: String): List<TableBlock> {
        val out = mutableListOf<TableBlock>()
        walk(MarkdownParse.parse(md)) { if (it is TableBlock) out.add(it) }
        return out
    }

    private fun text(n: Node): String {
        val sb = StringBuilder()
        walk(n) { if (it is Text) sb.append(it.literal) }
        return sb.toString()
    }

    /** Each row's cell texts. */
    private fun rows(t: TableBlock): List<List<String>> {
        val out = mutableListOf<List<String>>()
        walk(t) { r -> if (r is TableRow) { val cells = mutableListOf<String>(); var c = r.firstChild; while (c != null) { if (c is TableCell) cells.add(text(c)); c = c.next }; out.add(cells) } }
        return out
    }

    private fun paragraphs(md: String): List<String> {
        val out = mutableListOf<String>()
        walk(MarkdownParse.parse(md)) { if (it is Paragraph) out.add(text(it)) }
        return out
    }

    @Test fun tableWithBlankLineBefore() {
        val t = tables("前言\n\n|线|chat|干什么|\n|---|---|---|\n|ETA|w8|引擎参数面矩阵|")
        assertEquals(1, t.size)
        assertEquals(listOf(listOf("线", "chat", "干什么"), listOf("ETA", "w8", "引擎参数面矩阵")), rows(t[0]))
    }

    @Test fun tableRightAfterParagraph() {
        val md = "分工如下：\n|线|chat|干什么|\n|---|---|---|\n|ETA|w8|引擎参数面矩阵|\n|UI|w9|界面|"
        val t = tables(md)
        assertEquals(1, t.size)
        assertEquals(3, rows(t[0]).size)
        assertEquals(listOf("分工如下："), paragraphs(md))
    }

    @Test fun tableAfterMultiLineParagraph() {
        val t = tables("第一行\n第二行\n| a | b |\n| :-- | --: |\n| 1 | 2 |")
        assertEquals(1, t.size)
        assertEquals(listOf(listOf("a", "b"), listOf("1", "2")), rows(t[0]))
    }

    @Test fun rowsWithoutOuterPipes() {
        val t = tables("intro\na | b\n--- | ---\n1 | 2")
        assertEquals(1, t.size)
        assertEquals(listOf(listOf("a", "b"), listOf("1", "2")), rows(t[0]))
    }

    @Test fun crlfAndLoneCr() {
        assertEquals(1, tables("intro\r\n|a|b|\r\n|---|---|\r\n|1|2|").size)
        assertEquals(1, tables("intro\r|a|b|\r|---|---|\r|1|2|").size)
    }

    @Test fun tableAfterListItem() {
        assertEquals(1, tables("- item\n|a|b|\n|---|---|\n|1|2|").size)
    }

    @Test fun tableInsideQuote() {
        assertEquals(1, tables("> 说明\n> |a|b|\n> |---|---|\n> |1|2|").size)
        assertEquals("> 说明\n>\n> |a|b|\n> |---|---|", TableBreaks.separate("> 说明\n> |a|b|\n> |---|---|"))
    }

    @Test fun twoTablesBackToBackAfterText() {
        val md = "A:\n|a|b|\n|---|---|\n|1|2|\n\nB:\n|c|d|\n|---|---|\n|3|4|"
        assertEquals(2, tables(md).size)
    }

    @Test fun bodyRowThatLooksLikeDelimiterIsNotANewTable() {
        val md = "x\n|a|b|\n|---|---|\n|1|2|\n|---|---|"
        assertEquals("x\n\n|a|b|\n|---|---|\n|1|2|\n|---|---|", TableBreaks.separate(md))
        assertEquals(1, tables(md).size)
    }

    @Test fun untouchedInputs() {
        // No table: setext heading, mismatched columns, pipes in prose, fenced code.
        for (md in listOf(
            "Title | x\n---",
            "text\n|a|b|c|\n|---|---|\n|1|2|3|",
            "a | b is fine\nnext line",
            "```\ntext\n|a|b|\n|---|---|\n```",
            "text\n    |a|b|\n    |---|---|",
        )) assertEquals(md, TableBreaks.separate(md))
        assertEquals(0, tables("```md\nintro\n|a|b|\n|---|---|\n```").size)
    }

    @Test fun cellsSplitting() {
        assertEquals(listOf("a", "b"), TableBreaks.cells("|a|b|"))
        assertEquals(listOf("a ", " b"), TableBreaks.cells("a | b"))
        assertEquals(listOf("a\\|x", "b"), TableBreaks.cells("| a\\|x | b |").map { it.trim() })
    }

    @Test fun splitterKeepsTableWithItsParagraph() {
        val blocks = MarkdownSplitter.split("看：\n|a|b|\n|---|---|\n|1|2|\n\n结尾")
        assertEquals(2, blocks.size)
        assertEquals(1, tables(blocks[0].text).size)
    }
}
