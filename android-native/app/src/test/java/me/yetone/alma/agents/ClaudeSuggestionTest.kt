package me.yetone.alma.agents

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** Claude Code's next-prompt suggestion: dim text on an empty prompt line. */
class ClaudeSuggestionTest {
    @Test fun dimTextOnAnEmptyPrompt() {
        assertEquals("run the tests", ClaudeSuggestion.parse("some output\r\n────\r\n❯ \u001b[2mrun the tests\u001b[0m\r\n────\r\n"))
    }

    @Test fun herdrCoreDim() {
        // Herdr Core's repaint draws dim as "ESC[0;2m" (hc 0.1.16).
        assertEquals("继续", ClaudeSuggestion.parse("────\n❯ \u001b[0;2m继续\u001b[0m\n────"))
    }

    @Test fun typedTextIsNoSuggestion() {
        assertNull(ClaudeSuggestion.parse("❯ hello there\r\n"))
    }
}
