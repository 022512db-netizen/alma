package me.yetone.alma.chat

import org.junit.Assert.*
import org.junit.Test

/** Discord (Blues): Stop had turned into Send while the desktop compacted
 *  the context, and stayed so though the reply went on. */
class MissedTurnTest {
    @Test fun outputOnAnIdlePageAsksOnceThenLessAndLess() {
        var t = 100_000L
        val m = MissedTurn { t }
        assertTrue("a turn never heard of", m.due(false))
        t += 1_000; assertFalse(m.due(false))
        t += 2_000; assertTrue(m.due(false))
        t += 3_000; assertFalse("now waits 6 s", m.due(false))
        var asked = 0
        repeat(600) { t += 1_000; if (m.due(false)) asked++ }
        assertTrue("asked $asked times in ten minutes", asked in 8..14)
    }

    @Test fun aRunningTurnAndItsTailDoNotAsk() {
        var t = 100_000L
        val m = MissedTurn { t }
        repeat(50) { t += 100; assertFalse(m.due(true)) }
        t += 500; assertFalse("trails the end", m.due(false))
        t += 2_000; assertFalse(m.due(false))
        t += 1_000; assertTrue("still coming in 3.5 s later", m.due(false))
        assertFalse(m.due(true))
        t += 4_000; assertTrue("a new turn starts afresh", m.due(false))
    }

    @Test fun onlyATurnsOwnOutputCounts() {
        assertTrue("text_append" in MissedTurn.OUTPUT)
        assertFalse("metadata_update" in MissedTurn.OUTPUT)
        assertFalse("tool_output_streaming" in MissedTurn.OUTPUT)
    }
}
