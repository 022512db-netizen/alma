package me.yetone.alma.agents

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** Stopped before it answers, Claude Code puts the prompt back in its
 *  input box; the phone takes it from there (rows as Claude Code 2.1 draws them). */
class ClaudeInputTest {
    private val rule = "\u001b[38;5;244m────────────────────\u001b[39m"
    private val status = "  \u001b[38;5;39mOpus\u001b[38;5;246m \u001b[2m│\u001b[0m 22%"

    private fun screen(box: List<String>): String =
        (listOf("\u001b[38;5;246m\u001b[48;5;237m❯ \u001b[38;5;231mearlier message\u001b[39m", "⏺ An answer.", rule) + box + listOf(rule, status)).joinToString("\r\n")

    @Test fun restoredPrompt() {
        assertEquals(listOf("alpha message one"), ClaudeInput.typedRows(screen(listOf("\u001b[39m❯ alpha message one"))))
    }

    @Test fun restoredLinesAndADrawnCursor() {
        val s = screen(listOf("\u001b[39m❯ gamma line one", "  gamma line two\u001b[7m \u001b[27m"))
        assertEquals(listOf("gamma line one", "gamma line two"), ClaudeInput.typedRows(s))
    }

    @Test fun emptyBoxAndDimTextAreNothing() {
        assertNull(ClaudeInput.typedRows(screen(listOf("\u001b[38;5;246m❯ \u001b[39m"))))
        assertNull(ClaudeInput.typedRows(screen(listOf("❯ \u001b[2mrun the tests\u001b[0m"))))
        // The cursor sits on the placeholder's first letter.
        assertNull(ClaudeInput.typedRows(screen(listOf("❯ \u001b[7mT\u001b[0;2mry \"fix lint errors\"\u001b[0m"))))
    }

    @Test fun a256ColourIsNotDim() {
        // 38;5;2 is green, not SGR 2.
        assertEquals(listOf("green words"), ClaudeInput.typedRows(screen(listOf("❯ \u001b[38;5;2mgreen words\u001b[39m"))))
    }

    @Test fun noBoxUnderTheLastPromptLine() {
        assertNull(ClaudeInput.typedRows("❯ hello there\r\nsome output\r\n"))
    }

    @Test fun restoredAsSentWhenTheTerminalWrappedIt() {
        val sent = listOf("older", "a long message that the terminal wrapped onto two rows")
        assertEquals(sent[1], ClaudeInput.restored(listOf("a long message that the terminal", "wrapped onto two rows"), sent))
    }

    @Test fun queuedPromptsComeBackOnTheirOwnLines() {
        assertEquals("queued two\nqueued three", ClaudeInput.restored(listOf("queued two", "queued three"), listOf("first", "queued two", "queued three")))
    }

    @Test fun unknownTextComesBackAsDrawn() {
        assertEquals("typed on the Mac\nsecond row", ClaudeInput.restored(listOf("typed on the Mac", "second row"), listOf("something else")))
    }
}
