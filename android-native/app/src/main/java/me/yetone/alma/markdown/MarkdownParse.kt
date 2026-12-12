package me.yetone.alma.markdown

import org.commonmark.ext.autolink.AutolinkExtension
import org.commonmark.ext.gfm.strikethrough.StrikethroughExtension
import org.commonmark.ext.gfm.tables.TablesExtension
import org.commonmark.ext.task.list.items.TaskListItemsExtension
import org.commonmark.node.Node
import org.commonmark.parser.Parser

/** The one parse every prose block goes through. */
object MarkdownParse {
    private val parser: Parser = Parser.builder()
        .extensions(listOf(TablesExtension.create(), StrikethroughExtension.create(), TaskListItemsExtension.create(), AutolinkExtension.create()))
        .build()

    fun parse(text: String): Node = parser.parse(TableBreaks.separate(CJKStrong.rescue(WinPaths.protect(MathText.rewrite(text)))))
}

/**
 * GFM lets a table interrupt a paragraph (`说明：\n|a|b|\n|---|---|`), and
 * the desktop (remark-gfm) and iOS (cmark-gfm) render that as a table.
 * commonmark-java's table extension only takes a header that is the whole
 * paragraph so far, so the rows came out as one run-on paragraph of pipes.
 * Before parsing, a header row with text right above it gets a blank line
 * (inside a quote, a bare `>` line) in front. Fenced code is left alone.
 */
object TableBreaks {
    private val delimiterCell = Regex("""^[ \t]*:?-+:?[ \t]*$""")
    private val quotePrefix = Regex("""^(?: {0,3}>)+ ?""")

    fun separate(text: String): String {
        val src = if (text.indexOf('\r') >= 0) text.replace("\r\n", "\n").replace('\r', '\n') else text
        if (src.indexOf('|') < 0 || src.indexOf('-') < 0) return src
        val lines = src.split("\n")
        val out = ArrayList<String>(lines.size + 4)
        var inFence = false
        var fence = ""
        var inTable = false
        var changed = false
        for (i in lines.indices) {
            val line = lines[i]
            val t = line.trimStart(' ')
            if (inFence) {
                out.add(line)
                if (t.startsWith(fence) && t.drop(3).all { it == ' ' || it == '`' || it == '~' }) inFence = false
                continue
            }
            if (t.startsWith("```") || t.startsWith("~~~")) {
                inFence = true
                fence = t.take(3)
                inTable = false
                out.add(line)
                continue
            }
            val (prefix, body) = splitQuote(line)
            if (inTable) {
                if (body.isBlank()) inTable = false
                out.add(line)
                continue
            }
            val next = lines.getOrNull(i + 1)
            if (next != null && isHeader(body) && isDelimiter(splitQuote(next).second, cells(body).size)) {
                val prev = out.lastOrNull()
                if (prev != null && splitQuote(prev).second.isNotBlank()) {
                    out.add(prefix.trimEnd())
                    changed = true
                }
                inTable = true
            }
            out.add(line)
        }
        return if (changed) out.joinToString("\n") else src
    }

    private fun splitQuote(line: String): Pair<String, String> {
        val m = quotePrefix.find(line) ?: return "" to line
        return m.value to line.substring(m.value.length)
    }

    /** Indented four or more it is code; inserting a blank line would make it a code block. */
    private fun isHeader(body: String): Boolean =
        body.indexOf('|') >= 0 && body.takeWhile { it == ' ' }.length < 4

    private fun isDelimiter(body: String, headerCells: Int): Boolean {
        if (body.indexOf('|') < 0 || body.indexOf('-') < 0) return false
        val c = cells(body)
        return c.size == headerCells && c.all { delimiterCell.matches(it) }
    }

    /** A row's cells: unescaped pipes split, one leading and one trailing pipe dropped. */
    internal fun cells(row: String): List<String> {
        var s = row.trim()
        if (s.startsWith("|")) s = s.substring(1)
        if (s.endsWith("|") && !s.endsWith("\\|")) s = s.dropLast(1)
        val out = mutableListOf<String>()
        val cur = StringBuilder()
        var i = 0
        while (i < s.length) {
            val ch = s[i]
            if (ch == '\\' && i + 1 < s.length) { cur.append(ch).append(s[i + 1]); i += 2; continue }
            if (ch == '|') { out.add(cur.toString()); cur.clear() } else cur.append(ch)
            i++
        }
        out.add(cur.toString())
        return out
    }
}
