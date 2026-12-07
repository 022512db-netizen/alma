// Line-level diff for the Changes view. Common prefix/suffix are peeled
// off first, then Myers O((N+M)D) shortest-edit-script over what is left;
// diffs exceeding MAX_EDIT_DISTANCE edits fall back to "all removed, all
// added" so memory stays bounded on completely unrelated huge files.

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
        val a = lines(old)
        val b = lines(new)
        var pre = 0
        while (pre < a.size && pre < b.size && a[pre] == b[pre]) pre += 1
        var suf = 0
        while (suf < a.size - pre && suf < b.size - pre && a[a.size - 1 - suf] == b[b.size - 1 - suf]) suf += 1
        val ma = a.subList(pre, a.size - suf)
        val mb = b.subList(pre, b.size - suf)
        if (ma.isEmpty()) return Counts(mb.size, 0)
        if (mb.isEmpty()) return Counts(0, ma.size)
        val d = myersDistance(ma, mb)
        if (d >= 0) {
            val added = (d + mb.size - ma.size) / 2
            return Counts(added, d - added)
        }
        return Counts(mb.size, ma.size)
    }

    private fun intern(a: List<String>, b: List<String>): Pair<IntArray, IntArray> {
        val n = a.size
        val m = b.size
        val map = HashMap<String, Int>(n + (m ushr 2) + 16)
        val idA = IntArray(n)
        val idB = IntArray(m)
        var nextId = 1
        for (i in 0 until n) {
            val s = a[i]
            val existing = map[s]
            if (existing != null) {
                idA[i] = existing
            } else {
                map[s] = nextId
                idA[i] = nextId
                nextId += 1
            }
        }
        for (i in 0 until m) {
            val s = b[i]
            val existing = map[s]
            if (existing != null) {
                idB[i] = existing
            } else {
                map[s] = nextId
                idB[i] = nextId
                nextId += 1
            }
        }
        return idA to idB
    }

    private fun myersDistance(a: List<String>, b: List<String>): Int {
        val n = a.size
        val m = b.size
        val (idA, idB) = intern(a, b)
        val maxD = minOf(n + m, MAX_EDIT_DISTANCE)
        val offset = maxD
        val v = IntArray(2 * maxD + 1)
        for (d in 0..maxD) {
            var k = -d
            while (k <= d) {
                var x = if (k == -d || (k != d && v[offset + k - 1] < v[offset + k + 1])) {
                    v[offset + k + 1]
                } else {
                    v[offset + k - 1] + 1
                }
                var y = x - k
                while (x < n && y < m && idA[x] == idB[y]) {
                    x += 1
                    y += 1
                }
                v[offset + k] = x
                if (x >= n && y >= m) return d
                k += 2
            }
        }
        return -1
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

    /** Bounds Myers edit-distance search so worst-case trace memory stays <= ~16 MB
     *  even on unrelated 50k-line files, while diffs with <= 2,048 edited lines run
     *  in O((N+M)D) instead of O(N*M). */
    private const val MAX_EDIT_DISTANCE = 2048

    private fun middle(a: List<String>, b: List<String>): List<Pair<Op, String>> {
        if (a.isEmpty()) return b.map { Op.Insert to it }
        if (b.isEmpty()) return a.map { Op.Delete to it }
        val n = a.size
        val m = b.size
        val (idA, idB) = intern(a, b)
        val maxD = minOf(n + m, MAX_EDIT_DISTANCE)
        val offset = maxD
        val v = IntArray(2 * maxD + 1)
        val trace = ArrayList<IntArray>(minOf(maxD + 1, 64))
        var foundD = -1

        for (d in 0..maxD) {
            trace.add(v.copyOfRange(offset - d, offset + d + 1))
            var k = -d
            while (k <= d) {
                var x = if (k == -d || (k != d && v[offset + k - 1] < v[offset + k + 1])) {
                    v[offset + k + 1] // down (insert from b)
                } else {
                    v[offset + k - 1] + 1 // right (delete from a)
                }
                var y = x - k
                while (x < n && y < m && idA[x] == idB[y]) {
                    x += 1
                    y += 1
                }
                v[offset + k] = x
                if (x >= n && y >= m) {
                    foundD = d
                    break
                }
                k += 2
            }
            if (foundD >= 0) break
        }

        if (foundD < 0) {
            return a.map { Op.Delete to it } + b.map { Op.Insert to it }
        }

        val revOps = ByteArray(n + m)
        val revIdx = IntArray(n + m)
        var revLen = 0
        var x = n
        var y = m
        for (d in foundD downTo 1) {
            val snap = trace[d]
            val k = x - y
            val prevK = if (k == -d || (k != d && snap[d + k - 1] < snap[d + k + 1])) k + 1 else k - 1
            val prevX = snap[d + prevK]
            val prevY = prevX - prevK
            while (x > prevX && y > prevY) {
                x -= 1
                y -= 1
                revOps[revLen] = 0
                revIdx[revLen] = x
                revLen += 1
            }
            if (x == prevX) {
                y -= 1
                revOps[revLen] = 1
                revIdx[revLen] = y
                revLen += 1
            } else {
                x -= 1
                revOps[revLen] = 2
                revIdx[revLen] = x
                revLen += 1
            }
        }
        while (x > 0 && y > 0) {
            x -= 1
            y -= 1
            revOps[revLen] = 0
            revIdx[revLen] = x
            revLen += 1
        }

        // Emit forward, grouping deletions before insertions within each hunk.
        val out = ArrayList<Pair<Op, String>>(revLen)
        val dels = ArrayList<Pair<Op, String>>()
        val adds = ArrayList<Pair<Op, String>>()
        fun flush() {
            if (dels.isNotEmpty()) { out.addAll(dels); dels.clear() }
            if (adds.isNotEmpty()) { out.addAll(adds); adds.clear() }
        }
        for (i in revLen - 1 downTo 0) {
            when (revOps[i].toInt()) {
                0 -> { flush(); out.add(Op.Equal to a[revIdx[i]]) }
                2 -> dels.add(Op.Delete to a[revIdx[i]])
                else -> adds.add(Op.Insert to b[revIdx[i]])
            }
        }
        flush()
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
