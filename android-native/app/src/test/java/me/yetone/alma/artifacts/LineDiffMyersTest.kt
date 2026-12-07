package me.yetone.alma.artifacts

import me.yetone.alma.markdown.CJKStrong
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Test
import java.util.Random

class LineDiffMyersTest {
    private fun naiveLcsLen(a: List<String>, b: List<String>): Int {
        val n = a.size
        val m = b.size
        val w = m + 1
        val dp = IntArray((n + 1) * w)
        for (i in n - 1 downTo 0) {
            for (j in m - 1 downTo 0) {
                dp[i * w + j] = if (a[i] == b[j]) dp[(i + 1) * w + j + 1] + 1
                else maxOf(dp[(i + 1) * w + j], dp[i * w + j + 1])
            }
        }
        return dp[0]
    }

    @Test
    fun matchesOptimalLcsAcrossRandomInputs() {
        val rng = Random(0x12345678L)
        val vocab = arrayOf("alpha", "beta", "gamma", "delta", "eps", "zeta", "")
        repeat(120) { trial ->
            val n = rng.nextInt(45)
            val m = rng.nextInt(45)
            val oldS = (0 until n).joinToString("\n") { vocab[rng.nextInt(vocab.size)] } + if (n > 0) "\n" else ""
            val newS = (0 until m).joinToString("\n") { vocab[rng.nextInt(vocab.size)] } + if (m > 0) "\n" else ""
            val got = LineDiff.diff(oldS, newS)
            assertEquals("old trial $trial", LineDiff.lines(oldS), got.filter { it.op != LineDiff.Op.Insert }.map { it.text })
            assertEquals("new trial $trial", LineDiff.lines(newS), got.filter { it.op != LineDiff.Op.Delete }.map { it.text })
            var sawInsert = false
            for (l in got) {
                when (l.op) {
                    LineDiff.Op.Equal -> sawInsert = false
                    LineDiff.Op.Insert -> sawInsert = true
                    LineDiff.Op.Delete -> assertFalse("delete after insert trial $trial", sawInsert)
                }
            }
            val eqCount = got.count { it.op == LineDiff.Op.Equal }
            assertEquals("optimal LCS trial $trial", naiveLcsLen(LineDiff.lines(oldS), LineDiff.lines(newS)), eqCount)
            val c = LineDiff.counts(oldS, newS)
            assertEquals("added trial $trial", got.count { it.op == LineDiff.Op.Insert }, c.added)
            assertEquals("removed trial $trial", got.count { it.op == LineDiff.Op.Delete }, c.removed)
        }
    }

    @Test
    fun handlesTenThousandLineFilesAndBenchmarks() {
        fun makeFile(n: Int, edits: Set<Int>, prefix: String): String =
            (0 until n).joinToString("\n") { i ->
                if (i in edits) "$prefix modified line $i" else "    val value_$i = computeStep($i)"
            } + "\n"

        val edits2k = setOf(0, 120, 340, 512, 777, 999, 1234, 1500, 1750, 1999)
        val old2k = makeFile(2000, emptySet(), "old")
        val new2k = makeFile(2000, edits2k, "new")
        assertEquals(LineDiff.Counts(10, 10), LineDiff.counts(old2k, new2k))

        val edits10k = setOf(0, 1000, 2500, 5000, 7500, 9999)
        val old10k = makeFile(10000, emptySet(), "old")
        val new10k = makeFile(10000, edits10k, "new")
        assertEquals(LineDiff.Counts(6, 6), LineDiff.counts(old10k, new10k))

        if (System.getenv("ALMA_PERF_BASELINE") == "1") {
            val a2k = LineDiff.lines(old2k)
            val b2k = LineDiff.lines(new2k)
            fun p50(iters: Int, fn: () -> Int): Double {
                repeat(3) { fn() }
                val ts = DoubleArray(iters)
                for (i in 0 until iters) {
                    val t0 = System.nanoTime()
                    fn()
                    ts[i] = (System.nanoTime() - t0) / 1e6
                }
                ts.sort()
                return ts[iters / 2]
            }
            val oldMs = p50(9) { naiveLcsLen(a2k, b2k) }
            val newMs = p50(25) { LineDiff.diff(old2k, new2k).size }
            val cntMs = p50(25) { LineDiff.counts(old2k, new2k).added }
            val tenKMs = p50(15) { LineDiff.diff(old10k, new10k).size }
            println("ANDROID W4 | LineDiff 2k naive=%.3fms myers=%.3fms (%.1fx) counts=%.3fms 10k=%.3fms".format(oldMs, newMs, oldMs / newMs, cntMs, tenKMs))
        }
    }

    @Test
    fun cjkStrongScannerMatchesRegex() {
        val run = Regex("""\*\*([^\n*`]+?)\*\*""")
        fun isPunct(c: Char?): Boolean {
            if (c == null) return false
            return when (Character.getType(c).toByte()) {
                Character.CONNECTOR_PUNCTUATION, Character.DASH_PUNCTUATION, Character.START_PUNCTUATION,
                Character.END_PUNCTUATION, Character.INITIAL_QUOTE_PUNCTUATION, Character.FINAL_QUOTE_PUNCTUATION,
                Character.OTHER_PUNCTUATION, Character.MATH_SYMBOL, Character.CURRENCY_SYMBOL,
                Character.MODIFIER_SYMBOL, Character.OTHER_SYMBOL -> true
                else -> false
            }
        }
        fun isLetter(c: Char?) = c != null && !c.isWhitespace() && !isPunct(c)
        fun refFix(s: String): String {
            if (!s.contains("**")) return s
            val out = StringBuilder()
            var cursor = 0
            for (m in run.findAll(s)) {
                var inner = m.groupValues[1]
                val f = inner.firstOrNull()
                val l = inner.lastOrNull()
                if (f == null || l == null || f.isWhitespace() || l.isWhitespace()) continue
                val before = if (m.range.first > 0) s[m.range.first - 1] else null
                val after = if (m.range.last + 1 < s.length) s[m.range.last + 1] else null
                var lead = ""
                var trail = ""
                if (isPunct(inner.lastOrNull()) && isLetter(after)) {
                    val idx = inner.indexOfLast { !isPunct(it) }
                    val cut = if (idx >= 0) idx + 1 else 0
                    trail = inner.substring(cut); inner = inner.substring(0, cut)
                }
                if (isPunct(inner.firstOrNull()) && isLetter(before)) {
                    val idx = inner.indexOfFirst { !isPunct(it) }
                    val cut = if (idx >= 0) idx else inner.length
                    lead = inner.substring(0, cut); inner = inner.substring(cut)
                }
                if ((lead.isEmpty() && trail.isEmpty()) || inner.isEmpty() || inner.first().isWhitespace() || inner.last().isWhitespace()) continue
                out.append(s, cursor, m.range.first)
                out.append(lead).append("**").append(inner).append("**").append(trail)
                cursor = m.range.last + 1
            }
            out.append(s.substring(cursor))
            return out.toString()
        }
        fun refRescue(text: String): String =
            if (!text.contains("**")) text else text.split("`").mapIndexed { i, s -> if (i % 2 == 0) refFix(s) else s }.joinToString("`")

        val rng = Random(0xBEEFL)
        val toks = arrayOf("*", "**", "***", "`", "\n", " ", "中", "文", "a", "。", "「", "」", "！")
        repeat(250) { trial ->
            val s = (0 until (1 + rng.nextInt(30))).joinToString("") { toks[rng.nextInt(toks.size)] }
            assertEquals("trial $trial input=$s", refRescue(s), CJKStrong.rescue(s))
        }

        if (System.getenv("ALMA_PERF_BASELINE") == "1") {
            val cjk20k = "这是一段包含**「中文标点」。**继续叙述的段落，以及 `inline **code。**` 和普通**英文bold**词组。\n".repeat(240)
            val clean20k = "这是一段包含 **正常加粗** 的中文段落，以及 `code` 和 `more_code` 片段，无需重写。\n".repeat(240)
            fun p50(iters: Int, fn: () -> Int): Double {
                repeat(5) { fn() }
                val ts = DoubleArray(iters)
                for (i in 0 until iters) {
                    val t0 = System.nanoTime()
                    fn()
                    ts[i] = (System.nanoTime() - t0) / 1e6
                }
                ts.sort()
                return ts[iters / 2]
            }
            val rEd = p50(25) { refRescue(cjk20k).length }
            val nEd = p50(25) { CJKStrong.rescue(cjk20k).length }
            val rCl = p50(25) { refRescue(clean20k).length }
            val nCl = p50(25) { CJKStrong.rescue(clean20k).length }
            println("ANDROID W4 | CJKStrong 20KB edits old=%.3fms new=%.3fms (%.1fx) | clean old=%.3fms new=%.3fms (%.1fx)".format(rEd, nEd, rEd / nEd, rCl, nCl, rCl / nCl))
        }
    }
}
