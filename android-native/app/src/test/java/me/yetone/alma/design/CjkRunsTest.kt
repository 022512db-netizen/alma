package me.yetone.alma.design

import org.junit.Assert.assertEquals
import org.junit.Test

class CjkRunsTest {
    @Test fun latinHasNoRuns() {
        assertEquals(emptyList<IntRange>(), CjkRuns.of("Fix the build, update README → CI"))
    }

    @Test fun mixedTextFindsEachCjkRun() {
        val s = "修复了 build 失败的问题，更新 README 和 CI config"
        val runs = CjkRuns.of(s).map { s.substring(it) }
        assertEquals(listOf("修复了", "失败的问题，更新", "和"), runs)
    }

    @Test fun kanaHangulAndSurrogatePairs() {
        val s = "ラーメン ok 한국어 𠀋x"
        val runs = CjkRuns.of(s).map { s.substring(it) }
        assertEquals(listOf("ラーメン", "한국어", "𠀋"), runs)
    }
}
