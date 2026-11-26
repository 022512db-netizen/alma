package me.yetone.alma.agents

import androidx.compose.ui.graphics.Color
import androidx.test.ext.junit.runners.AndroidJUnit4
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

/** The terminal's cursor on an agent's screen: marked where herdr says it
 *  is, kept with its cell through reflow, drawn as a block. */
@RunWith(AndroidJUnit4::class)
class TerminalCursorTest {
    private val mark = TerminalCursor.MARK
    private val blank = TerminalCursor.BLANK
    private val colors = AnsiColors(Color.White, Color.Gray, Color.Black)

    @Test fun fromReadsRowColAndHidesWhenInvisible() {
        assertEquals(TerminalCursor(3, 7), TerminalCursor.from(JsonValue.of("row" to 3, "col" to 7, "visible" to true)))
        assertEquals(TerminalCursor(0, 0), TerminalCursor.from(JsonValue.of("row" to 0, "col" to 0)))
        assertNull(TerminalCursor.from(JsonValue.of("row" to 3, "col" to 7, "visible" to false)))
        assertNull(TerminalCursor.from(null))
        assertNull(TerminalCursor.from(JsonValue.Null))
    }

    @Test fun marksTheCellUnderTheCursor() {
        assertEquals("ab${mark}cd", TerminalCursor(0, 2).marking("abcd"))
        assertEquals("a$mark${blank}b", TerminalCursor(0, 1).marking("a b"))
        assertEquals("\u001B[31ma${mark}b\u001B[0m", TerminalCursor(0, 1).marking("\u001B[31mab\u001B[0m"))
        assertEquals("${mark}中x", TerminalCursor(0, 1).marking("中x"))
    }

    @Test fun pastTheEndAddsRowsAndCells() {
        assertEquals("❯ ls$mark$blank", TerminalCursor(0, 4).marking("❯ ls"))
        assertEquals("❯ ls  $mark$blank", TerminalCursor(0, 6).marking("❯ ls"))
        assertEquals("a\n\n$mark$blank", TerminalCursor(2, 0).marking("a"))
    }

    @Test fun reflowKeepsTheCursorAtTheEndOfALine() {
        val raw = TerminalCursor(1, 2).marking("hello\n❯ ")
        val out = TerminalReflow.reflow(raw, 80, 40)
        assertTrue(out, out.endsWith("❯ $mark$blank"))
    }

    @Test fun drawsTheCellAsABlock() {
        val parsed = ANSIText.parse("ab${mark}cd", colors)
        assertEquals("abcd", parsed.text)
        val c = parsed.text.indexOf('c')
        val at = parsed.spanStyles.filter { it.start <= c && c < it.end && it.item.background != Color.Unspecified }
        assertEquals(listOf(Color.White), at.map { it.item.background })
        val d = parsed.text.indexOf('d')
        assertTrue(parsed.spanStyles.none { it.start <= d && d < it.end && it.item.background != Color.Unspecified })
    }

    @Test fun aMarkAtTheEndOfALineStaysOnIt() {
        val parsed = ANSIText.parse("ab$mark\ncd", colors)
        assertTrue(parsed.spanStyles.none { it.item.background != Color.Unspecified })
    }

    @Test fun stripLeavesNoMark() {
        assertEquals("❯ ls$blank", ANSIText.strip("❯ ls$mark$blank"))
    }
}
