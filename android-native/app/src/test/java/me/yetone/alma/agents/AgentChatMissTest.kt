package me.yetone.alma.agents

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** The chat emptied out at random: a read the computer answered with the
 *  pane missing for a moment (its herdr read timed out) or no session for a
 *  moment wiped every message. */
class AgentChatMissTest {
    @Test fun aMomentsMissKeepsTheChat() {
        for (code in listOf("no_agent_session", "transcript_not_found", "unsupported_agent")) {
            assertTrue(code, chatKeepsThrough(code, since = 0, now = 0))
            assertTrue(code, chatKeepsThrough(code, since = 0, now = CHAT_MISS_GRACE_MS - 1))
        }
    }

    @Test fun onlyALastingMissEmptiesIt() {
        assertFalse(chatKeepsThrough("no_agent_session", since = 0, now = CHAT_MISS_GRACE_MS))
        assertFalse(chatKeepsThrough("transcript_not_found", since = 0, now = CHAT_MISS_GRACE_MS + 5_000))
    }

    @Test fun aMissingPaneOrAReadErrorNeverEmptiesIt() {
        assertTrue(chatKeepsThrough("pane_not_found", since = 0, now = 3_600_000))
        assertTrue(chatKeepsThrough("read_failed", since = 0, now = 3_600_000))
    }
}
