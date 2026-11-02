// A pane's screen laid out again at the phone's width. Lines the Mac's pane
// wrapped (the terminal's own soft wrap, or a TUI wrapping its paragraphs)
// are joined back into paragraphs, then wrapped at the phone's columns,
// keeping each paragraph's hanging indent, colors and styles.
// Port of Agents/TerminalReflow.swift. A Swift Character is a grapheme
// cluster; here each is a String from `graphemes`.

package me.yetone.alma.agents

import java.text.BreakIterator

/** A string's user-perceived characters (Swift's `Array(string)`). */
internal fun graphemes(s: String): List<String> {
    if (s.isEmpty()) return emptyList()
    val it = BreakIterator.getCharacterInstance()
    it.setText(s)
    val out = ArrayList<String>(s.length)
    var start = it.first()
    var end = it.next()
    while (end != BreakIterator.DONE) {
        out.add(s.substring(start, end))
        start = end
        end = it.next()
    }
    return out
}

object TerminalReflow {
    private sealed class Token {
        data class Escape(val s: String) : Token()
        data class Char(val c: String, val width: Int) : Token()
    }

    private val space = Token.Char(" ", 1)

    private fun Token.isSpace() = this is Token.Char && c == " "

    /** A space drawn on a background, such as the empty part of a meter or
     *  the padding of a highlighted tab: it shows, so it is never a place to
     *  break or a gap to close. */
    private const val painted = "\u00A0"

    /** What a meter is drawn with. */
    private val barCells = setOf("█", "▉", "▊", "▋", "▌", "▍", "▎", "▏", "░", "▒", "▓", painted)

    /** Box edges and rules: such lines are drawn, not written, so they are
     *  never joined to their neighbours. */
    private val boxLeading = setOf("│", "┃", "║", "╭", "╮", "╰", "╯", "├", "┤", "┌", "┐", "└", "┘", "─", "━", "═", "▐", "▌", "█", painted)
    private val boxTrailing = setOf("│", "┃", "║", "╮", "╯", "┐", "┘", "┤", "─", "━", "═")

    private val markerPattern = Regex("""\d{1,3}[.)]|[^\p{L}\p{N}]{1,2}""")

    private class Line(val tokens: List<Token>) {
        val chars: List<Pair<String, Int>> by lazy { tokens.mapNotNull { (it as? Token.Char)?.let { c -> c.c to c.width } } }

        val text: String
            get() = tokens.joinToString("") {
                when (it) {
                    is Token.Escape -> it.s
                    is Token.Char -> it.c
                }
            }

        /** Cells up to the last character that isn't a space. */
        val width: Int
            get() {
                val cs = chars
                val last = cs.indexOfLast { it.first != " " && it.first != painted }
                if (last < 0) return 0
                var w = 0
                for (k in 0..last) w += cs[k].second
                return w
            }

        val isBlank: Boolean get() = chars.all { it.first == " " }

        val indent: Int get() = chars.takeWhile { it.first == " " }.size

        val isBoxy: Boolean
            get() {
                val cs = chars.map { it.first }.filter { it != " " }
                val first = cs.firstOrNull() ?: return false
                val last = cs.last()
                return first in boxLeading || last in boxTrailing
            }

        /** Where the text starts after a list marker (`⏺ `, `- `, `1. `,
         *  `⎿  `), so wrapped lines line up under it. */
        val textStart: Int
            get() {
                val cs = chars.map { it.first }
                val start = indent
                var end = start
                while (end < cs.size && cs[end] != " ") end += 1
                val marker = cs.subList(start, end).joinToString("")
                if (!(end < cs.size && marker.isNotEmpty() && markerPattern.matches(marker))) return start
                var text = end
                while (text < cs.size && cs[text] == " ") text += 1
                return if (text < cs.size) text else start
            }

        /** The cells the first word takes: what didn't fit on the line above
         *  if this one is its continuation. A wide (CJK) character is a word
         *  by itself. */
        val firstWord: Pair<Int, Boolean>
            get() {
                val cs = chars.dropWhile { it.first == " " }
                val first = cs.firstOrNull() ?: return 0 to false
                if (first.second == 2) return 2 to true
                return cs.takeWhile { it.first != " " && it.second == 1 }.sumOf { it.second } to false
            }

        val endsWide: Boolean get() = chars.lastOrNull { it.first != " " }?.second == 2

        fun trimmingTrailingSpaces(): Line {
            val t = tokens.toMutableList()
            // Drop trailing spaces, keeping escapes that follow them.
            val kept = ArrayList<Token>()
            while (t.isNotEmpty()) {
                val last = t.last()
                if (last.isSpace() || (last is Token.Char && last.c == painted)) { t.removeAt(t.size - 1); continue }
                if (last is Token.Escape) { kept.add(0, last); t.removeAt(t.size - 1); continue }
                break
            }
            return Line(t + kept)
        }

        fun droppingIndent(n: Int): List<Token> {
            var left = n
            return tokens.filter { tok ->
                if (left > 0 && tok.isSpace()) { left -= 1; false } else true
            }
        }

        companion object {
            fun parsing(raw: String): Line {
                val tokens = ArrayList<Token>()
                val it = graphemes(raw).toMutableList()
                if (it.lastOrNull() == "\r") it.removeAt(it.size - 1)
                var i = 0
                while (i < it.size) {
                    val c = it[i]
                    if (c == "\u001b") {
                        var j = i + 1
                        if (j < it.size && it[j] == "[") {
                            j += 1
                            while (j < it.size && !(it[j].length == 1 && it[j][0].code in 0x40..0x7E)) j += 1
                            j += 1
                        } else if (j < it.size && it[j] == "]") {
                            while (j < it.size && it[j] != "\u0007" && !(it[j] == "\u001b" && j + 1 < it.size && it[j + 1] == "\\")) j += 1
                            j += if (j in it.indices && it[j] == "\u001b") 2 else 1
                        } else {
                            j += 1
                        }
                        j = minOf(j, it.size)
                        tokens.add(Token.Escape(it.subList(i, j).joinToString("")))
                        i = j
                        continue
                    }
                    if (c != "\r") tokens.add(Token.Char(c, TerminalCells.width(c)))
                    i += 1
                }
                return Line(tokens)
            }
        }
    }

    /** `raw` as the pane drew it at `paneColumns`, laid out at `width`. */
    fun reflow(raw: String, paneColumns: Int, width: Int): String {
        if (width < 8) return raw
        val rows = paintingSpaces(raw).split("\n").map { Line.parsing(it) }
        // A TUI often wraps a little short of the pane's edge: the widest
        // written line says where.
        val written = rows.filter { !it.isBoxy }.maxOfOrNull { it.width } ?: paneColumns
        val wrapAt = maxOf(1, minOf(paneColumns, if (written >= paneColumns * 3 / 5) written else paneColumns))
        val slack = 3

        val out = ArrayList<String>()
        var i = 0
        while (i < rows.size) {
            var line = rows[i]
            if (line.isBoxy) {
                out.addAll(wrap(fitBox(line, width), 0, width))
                i += 1
                continue
            }
            var hang = line.textStart
            var row = line
            while (i + 1 < rows.size) {
                val next = rows[i + 1]
                if (next.isBlank || next.isBoxy) break
                val rowWidth = row.width
                // The terminal's own wrap: the row filled the pane, and the
                // rest went on the next row from its first column.
                val soft = rowWidth >= paneColumns && next.indent == 0
                if (soft) {
                    hang = 0
                } else {
                    // A TUI's wrap: what follows lines up under the text, is
                    // no new list item, and its first word didn't fit.
                    if (!(next.indent == hang && next.textStart == next.indent)) break
                    val word = next.firstWord
                    val need = (if (word.second || row.endsWide) 0 else 1) + word.first
                    if (!(rowWidth + need > wrapAt - slack)) break
                }
                val tokens = (if (soft) line.tokens else line.trimmingTrailingSpaces().tokens).toMutableList()
                if (!soft && !(next.firstWord.second || row.endsWide)) tokens.add(space)
                tokens += next.droppingIndent(if (soft) 0 else hang)
                line = Line(tokens)
                row = next
                i += 1
            }
            out.addAll(wrap(line.trimmingTrailingSpaces(), minOf(hang, width / 3), width))
            i += 1
        }
        return out.joinToString("\n")
    }

    /** `raw` with each space drawn on a background (or in reverse video)
     *  made `painted`, the style carried from line to line. */
    fun paintingSpaces(raw: String): String {
        if (!raw.contains("\u001b[")) return raw
        var bg = false
        var reverse = false
        fun apply(params: String) {
            val ps = params.split(";")
            var k = 0
            while (k < ps.size) {
                // `48:5:102` carries its color in one parameter, `48;5;102` in the next ones.
                val colon = ps[k].contains(":")
                val code = ps[k].split(":").first().toIntOrNull() ?: 0
                val skip = if (!colon && k + 1 < ps.size) (if (ps[k + 1] == "5") 2 else 4) else 0
                when (code) {
                    0 -> { bg = false; reverse = false }
                    7 -> reverse = true
                    27 -> reverse = false
                    in 40..47, in 100..107 -> bg = true
                    49 -> bg = false
                    48 -> { bg = true; k += skip }
                    38, 58 -> k += skip
                }
                k += 1
            }
        }
        // Escapes and spaces are ASCII, so UTF-16 units are safe here.
        val out = StringBuilder(raw.length)
        var i = 0
        while (i < raw.length) {
            val c = raw[i]
            if (c == '\u001b' && i + 1 < raw.length && raw[i + 1] == '[') {
                var j = i + 2
                while (j < raw.length && raw[j].code !in 0x40..0x7E) j += 1
                if (j < raw.length && raw[j] == 'm') apply(raw.substring(i + 2, j))
                j = minOf(j + 1, raw.length)
                out.append(raw, i, j)
                i = j
                continue
            }
            out.append(if (c == ' ' && (bg || reverse)) '\u00A0' else c)
            i += 1
        }
        return out.toString()
    }

    /** A meter wider than the phone: shrunk to fit, keeping evenly spaced
     *  cells so it stays as full as it was. */
    private fun shrinkingBars(line: Line, width: Int): Line {
        var excess = line.width - width
        if (excess <= 0) return line
        val runs = ArrayList<List<Int>>()
        var run = ArrayList<Int>()
        line.tokens.forEachIndexed { k, tok ->
            if (tok !is Token.Char) return@forEachIndexed
            if (tok.c in barCells) run.add(k) else {
                if (run.size >= 10) runs.add(run)
                run = ArrayList()
            }
        }
        if (run.size >= 10) runs.add(run)
        val drop = HashSet<Int>()
        for (r in runs.sortedByDescending { it.size }) {
            if (excess <= 0) break
            val keep = maxOf(8, r.size - excess)
            if (keep >= r.size) continue
            val kept = (0 until keep).map { r[it * r.size / keep] }.toHashSet()
            drop.addAll(r.filter { it !in kept })
            excess -= r.size - keep
        }
        if (drop.isEmpty()) return line
        return Line(line.tokens.filterIndexed { k, _ -> k !in drop })
    }

    /** A boxed line made to fit: rules shortened and the padding before
     *  the right edge taken in. */
    private fun fitBox(line: Line, width: Int): Line {
        val fitted = Line.parsing(fittingRules(line.text, width)).trimmingTrailingSpaces()
        var excess = fitted.width - width
        val edge = fitted.tokens.indexOfLast { it is Token.Char && it.c in boxTrailing }
        if (excess <= 0 || edge < 0) return fitted
        val tokens = fitted.tokens.toMutableList()
        var k = edge - 1
        val gap = ArrayList<Int>()
        while (k >= 0) {
            val t = tokens[k]
            if (t.isSpace()) gap.add(k) else if (t is Token.Char) break
            k -= 1
        }
        // Indices descend, so removing in order keeps the rest valid.
        for (idx in gap.dropLast(1).take(excess)) {
            tokens.removeAt(idx)
            excess -= 1
        }
        return Line(tokens)
    }

    /** A line too wide for the phone with wide gaps in it, such as a prompt
     *  with a part pushed to the right edge: the widest gaps close to two
     *  spaces, as far as it takes to fit. */
    private fun closingGaps(line: Line, width: Int): Line {
        var excess = line.width - width
        if (excess <= 0) return line
        val leadIdx = line.tokens.indexOfFirst { it is Token.Char && it.c != " " }
        val lead = if (leadIdx < 0) 0 else leadIdx
        val gaps = ArrayList<List<Int>>()
        var run = ArrayList<Int>()
        line.tokens.forEachIndexed { k, tok ->
            if (k < lead || tok !is Token.Char) return@forEachIndexed
            if (tok.c == " ") run.add(k) else {
                if (run.size >= 4) gaps.add(run)
                run = ArrayList()
            }
        }
        if (gaps.isEmpty()) return line
        val drop = HashSet<Int>()
        for (gap in gaps.sortedByDescending { it.size }) {
            if (excess <= 0) break
            val cut = minOf(excess, gap.size - 2)
            drop.addAll(gap.take(cut))
            excess -= cut
        }
        return Line(line.tokens.filterIndexed { k, _ -> k !in drop })
    }

    /** One logical line broken into rows of at most `width` cells, at
     *  spaces where it can and around wide characters, each continuation
     *  indented by `hang`. */
    private fun wrap(input: Line, hang: Int, width: Int): List<String> {
        val line = closingGaps(shrinkingBars(input, width), width)
        if (line.width <= width) return listOf(line.text)
        val rows = ArrayList<String>()
        var current = ArrayList<Token>()
        var used = 0
        // Where the next row could start: the token index, and whether the
        // token before it is a space to drop.
        var breakAt: Pair<Int, Boolean>? = null
        val pad = List(hang) { space }

        fun emit(upTo: Int, dropSpace: Boolean) {
            val head = Line(current.subList(0, if (dropSpace) upTo - 1 else upTo).toList()).trimmingTrailingSpaces()
            rows.add(head.text)
            // Escapes on the row just written still apply to the next one,
            // as the parser carries style across lines.
            val rest = current.subList(upTo, current.size).dropWhile { it.isSpace() }
            current = ArrayList(pad + rest)
            used = Line(current).chars.sumOf { it.second }
            breakAt = null
        }

        for (tok in line.tokens) {
            if (tok !is Token.Char) {
                current.add(tok)
                continue
            }
            val c = tok.c
            val w = tok.width
            if (used + w > width && used > hang) {
                if (c == " ") { emit(current.size, false); continue }
                // Break at the last space unless that leaves the row mostly
                // empty; a word longer than that is cut where it is.
                val b = breakAt
                if (b != null && b.first > hang && Line(current.subList(0, b.first).toList()).width * 2 >= width) emit(b.first, b.second)
                else emit(current.size, false)
            }
            if (w == 2 && used > hang) breakAt = current.size to false
            current.add(tok)
            used += w
            if (c == " ") breakAt = current.size to true else if (w == 2) breakAt = current.size to false
        }
        val tail = Line(current).trimmingTrailingSpaces()
        if (!tail.isBlank || rows.isEmpty()) rows.add(tail.text)
        return rows
    }
}
