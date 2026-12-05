package me.yetone.alma.artifacts

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

// The file preview wraps a long line at the phone's width instead of making
// the page scroll sideways (X: @LinChristi58144).
class SourceWrapTest {
    private fun rows(s: String, columns: Int, wide: Float = 2f): List<String> {
        var start = 0
        return SourceWrap.breaks(s, 0, s.length, columns.toFloat(), wide).map { e -> s.substring(start, e).also { start = e } }
    }

    @Test fun shortAndEmptyLinesAreOneRow() {
        assertEquals(listOf("abc"), rows("abc", 10))
        assertEquals(listOf(""), rows("", 10))
    }

    @Test fun longLinesBreakAtASpaceNearTheEnd() {
        assertEquals(listOf("2026-12-04 ", "23:00:12 ", "[INFO] ok"), rows("2026-12-04 23:00:12 [INFO] ok", 12))
        // No space near the end: cut at the width.
        assertEquals(listOf("abcdefgh", "ijklmnop", "qr"), rows("abcdefghijklmnopqr", 8))
    }

    @Test fun wideCharactersTakeTwoColumns() {
        val line = "这是一段很长的中文会议纪要没有手动换行"
        val r = rows(line, 10)
        assertTrue(r.all { it.length <= 5 })
        assertEquals(line, r.joinToString(""))
        // A font that draws them 1.7 columns wide fits more to a row.
        assertEquals(listOf("这是一段很", "长的中文会"), rows("这是一段很长的中文会", 9, 1.7f))
    }

    @Test fun aSpaceAtTheBreakEndsTheRowInsteadOfStartingTheNext() {
        assertEquals(listOf("controlled ", "remotely"), rows("controlled remotely", 10))
    }

    @Test fun aRowNeverStartsWithAClosingMark() {
        assertEquals(listOf("一二三", "四，五"), rows("一二三四，五", 8))
        assertEquals(listOf("abc", "d) e"), rows("abcd) e", 4))
    }

    @Test fun neverSplitsASurrogatePair() {
        val line = "ab😀😀😀😀"
        val r = rows(line, 4)
        assertEquals(listOf("ab😀", "😀😀", "😀"), r)
    }
}
