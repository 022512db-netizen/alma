// Line-level diff for the Changes view. Common prefix/suffix are peeled
// off first, then an LCS over what is left; very large middles fall back
// to "all removed, all added" rather than a multi-second table.

package me.yetone.alma.artifacts

object LineDiff {
    enum class Op { Equal, Insert, Delete }

    data class Line(
        val id: Int,
        val op: Op,
        val text: String,
        val oldNumber: Int?,
        val newNumber: Int?,
    )

    /** One row of a rendered diff: a line, or a folded run of unchanged lines. */
    sealed class Row {
        data class LineRow(val line: Line) : Row()
        data class Gap(val gapId: Int, val count: Int) : Row()

        val id: String
            get() = when (this) {
                is LineRow -> "l${line.id}"
                is Gap -> "g$gapId"
            }
    }

    fun lines(text: String): List<String> {
        val parts = text.split('\n').toMutableList()
        if (parts.lastOrNull()?.isEmpty() == true) parts.removeAt(parts.size - 1)
        return parts
    }

    data class Counts(val added: Int, val removed: Int)

    fun counts(old: String, new: String): Counts {
        var added = 0
        var removed = 0
        for (l in diff(old, new)) {
            if (l.op == Op.Insert) added += 1 else if (l.op == Op.Delete) removed += 1
        }
        return Counts(added, removed)
    }

    fun diff(old: String, new: String): List<Line> {
        val a = lines(old)
        val b = lines(new)
        var pre = 0
        while (pre < a.size && pre < b.size && a[pre] == b[pre]) pre += 1
        var suf = 0
        while (suf < a.size - pre && suf < b.size - pre && a[a.size - 1 - suf] == b[b.size - 1 - suf]) suf += 1

        val ops = ArrayList<Pair<Op, String>>(a.size + b.size)
        for (i in 0 until pre) ops.add(Op.Equal to a[i])
        ops += middle(a.subList(pre, a.size - suf), b.subList(pre, b.size - suf))
        for (i in (a.size - suf) until a.size) ops.add(Op.Equal to a[i])

        val out = ArrayList<Line>(ops.size)
        var oldNo = 1
        var newNo = 1
        for ((i, pair) in ops.withIndex()) {
            val (op, text) = pair
            when (op) {
                Op.Equal -> {
                    out.add(Line(i, Op.Equal, text, oldNo, newNo)); oldNo += 1; newNo += 1
                }
                Op.Delete -> {
                    out.add(Line(i, Op.Delete, text, oldNo, null)); oldNo += 1
                }
                Op.Insert -> {
                    out.add(Line(i, Op.Insert, text, null, newNo)); newNo += 1
                }
            }
        }
        return out
    }

    private fun middle(a: List<String>, b: List<String>): List<Pair<Op, String>> {
        if (a.isEmpty()) return b.map { Op.Insert to it }
        if (b.isEmpty()) return a.map { Op.Delete to it }
        val n = a.size
        val m = b.size
        if (n.toLong() * m > 4_000_000L) {
            return a.map { Op.Delete to it } + b.map { Op.Insert to it }
        }
        // lcs[i][j] = LCS length of a[i...] and b[j...]
        val w = m + 1
        val lcs = IntArray((n + 1) * w)
        for (i in n - 1 downTo 0) {
            for (j in m - 1 downTo 0) {
                lcs[i * w + j] = if (a[i] == b[j]) lcs[(i + 1) * w + j + 1] + 1 else maxOf(lcs[(i + 1) * w + j], lcs[i * w + j + 1])
            }
        }
        val out = ArrayList<Pair<Op, String>>()
        var i = 0
        var j = 0
        while (i < n && j < m) {
            if (a[i] == b[j]) {
                out.add(Op.Equal to a[i]); i += 1; j += 1
            } else if (lcs[(i + 1) * w + j] >= lcs[i * w + j + 1]) {
                out.add(Op.Delete to a[i]); i += 1
            } else {
                out.add(Op.Insert to b[j]); j += 1
            }
        }
        while (i < n) { out.add(Op.Delete to a[i]); i += 1 }
        while (j < m) { out.add(Op.Insert to b[j]); j += 1 }
        return out
    }

    /** Fold long unchanged runs down to `context` lines either side of a change. */
    fun rows(lines: List<Line>, context: Int = 3): List<Row> {
        if (lines.none { it.op != Op.Equal }) return lines.map { Row.LineRow(it) }
        val keep = BooleanArray(lines.size)
        for ((i, l) in lines.withIndex()) {
            if (l.op == Op.Equal) continue
            for (k in maxOf(0, i - context)..minOf(lines.size - 1, i + context)) keep[k] = true
        }
        val rows = ArrayList<Row>()
        var i = 0
        var gapId = 0
        while (i < lines.size) {
            if (keep[i]) {
                rows.add(Row.LineRow(lines[i])); i += 1
            } else {
                var j = i
                while (j < lines.size && !keep[j]) j += 1
                rows.add(Row.Gap(gapId, j - i))
                gapId += 1
                i = j
            }
        }
        return rows
    }
}
