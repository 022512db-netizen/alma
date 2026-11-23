package me.yetone.alma.chat

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import kotlin.math.ceil

/** iOS ComposerBarLayout.wraps: a card once the words need a second line
 *  of the pill's field, or hold a line break. */
class ComposerBarLayoutTest {
    /** A monospaced font: each character 10dp wide. */
    private var measuredAt = -1f
    private val lines: (String, Float) -> Int = { s, w -> measuredAt = w; maxOf(1, ceil(s.length * 10f / w).toInt()) }

    @Test fun oneLineIsAPill() {
        assertFalse(ComposerBarLayout.wraps("", 400f, lines))
        assertFalse(ComposerBarLayout.wraps("Hello", 400f, lines))
    }

    @Test fun measuredAtThePillsFieldWidth() {
        ComposerBarLayout.wraps("Hello", 400f, lines)
        // 400 less padding 16, + and send 72, their spacing 4, the field's inset 12.
        assertEquals(296f, measuredAt)
        assertFalse(ComposerBarLayout.wraps("x".repeat(29), 400f, lines))
        assertTrue(ComposerBarLayout.wraps("x".repeat(30), 400f, lines))
    }

    @Test fun aLineBreakIsACard() {
        assertTrue(ComposerBarLayout.wraps("a\nb", 400f, lines))
    }

    @Test fun notLaidOutYetOrTooNarrowIsAPill() {
        assertFalse(ComposerBarLayout.wraps("x".repeat(200), 0f, lines))
        // 140 - 120 = 20dp of field: too narrow to judge.
        assertFalse(ComposerBarLayout.wraps("x".repeat(200), 140f, lines))
    }
}
