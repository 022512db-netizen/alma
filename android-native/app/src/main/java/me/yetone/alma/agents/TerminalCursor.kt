package me.yetone.alma.agents

import me.yetone.alma.support.JsonValue

/** The terminal's cursor on a pane's screen, as desktop draws it (herdr
 *  terminal.ts withCursor / cursorFrom): the pane's herdr says where it is
 *  (`read.cursor`, and the screen push's `cursor`), the cell there is marked,
 *  and ANSIText paints that cell as a block. Reflow keeps the mark with its
 *  cell, so the cursor stays on its character when the screen is laid out
 *  again at the phone's width. */
data class TerminalCursor(
    /** Rows from the top of the screen, columns in cells, both from 0. */
    val row: Int,
    val col: Int,
) {
    companion object {
        /** The cursor a read or a push carries, when the program shows it;
         *  null when it is hidden or the pane's herdr doesn't say. */
        fun from(v: JsonValue?): TerminalCursor? {
            val r = v?.get("row")?.double ?: return null
            val c = v["col"]?.double ?: return null
            if (r < 0 || c < 0) return null
            if (v["visible"]?.bool == false) return null
            return TerminalCursor(r.toInt(), c.toInt())
        }

        /** The OSC body that marks the next cell as the cursor's. */
        const val MARK_BODY = "alma-cursor"
        const val MARK = "\u001B]" + MARK_BODY + "\u0007"
        /** The cell the cursor sits on where there is no character: a figure
         *  space, one cell wide like a space, but one no reflow trims off the
         *  end of a line (as it does spaces and painted ones) or breaks at. */
        const val BLANK = " "
    }

    /** `raw` (the screen, rows from its top) with this cell marked as the
     *  cursor's, blank rows and cells added to reach it. */
    fun marking(raw: String): String {
        val lines = raw.split("\n").toMutableList()
        while (lines.size <= row) lines.add("")
        val line = lines[row]
        val it = graphemes(line)
        var used = 0
        var k = 0
        while (k < it.size) {
            val c = it[k]
            if (c == "\u001B") {
                // Past the escape, whatever it is.
                var j = k + 1
                if (j < it.size && it[j] == "[") {
                    j += 1
                    while (j < it.size && !(it[j].length == 1 && it[j][0].code in 0x40..0x7E)) j += 1
                    j += 1
                } else if (j < it.size && it[j] == "]") {
                    while (j < it.size && it[j] != "\u0007" && !(it[j] == "\u001B" && j + 1 < it.size && it[j + 1] == "\\")) j += 1
                    j += if (j < it.size && it[j] == "\u001B") 2 else 1
                } else {
                    j += 1
                }
                k = minOf(j, it.size)
                continue
            }
            if (c == "\r") { k += 1; continue }
            val w = TerminalCells.width(c)
            // On the cell, or on the second half of a wide one.
            if (used + w > col) {
                val cell = if (c == " ") BLANK else c
                lines[row] = it.subList(0, k).joinToString("") + MARK + cell + it.subList(k + 1, it.size).joinToString("")
                return lines.joinToString("\n")
            }
            used += w
            k += 1
        }
        // Past the end of what the row has: blanks up to it, in no color.
        val reset = if (line.contains("\u001B[")) "\u001B[0m" else ""
        lines[row] = line + reset + " ".repeat(maxOf(0, col - used)) + MARK + BLANK
        return lines.joinToString("\n")
    }
}
