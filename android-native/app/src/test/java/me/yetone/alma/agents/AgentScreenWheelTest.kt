package me.yetone.alma.agents

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** A full-screen agent keeps nothing above its screen; the phone's swipe
 *  turns its wheel then, and only for an agent known to take the wheel. */
class AgentScreenWheelTest {
    @Test fun onlyAFullScreenClaudeScrollsItself() {
        assertTrue(AgentScreenFeed.scrollsItself("claude", 0.0))
        assertFalse("lines above the screen read back as history", AgentScreenFeed.scrollsItself("claude", 272.0))
        assertFalse("pi doesn't ask for the mouse", AgentScreenFeed.scrollsItself("pi", 0.0))
        assertFalse("a shell", AgentScreenFeed.scrollsItself(null, 0.0))
        assertFalse("a terminal herdr has no scroll for", AgentScreenFeed.scrollsItself("claude", null))
    }

    /** herdr-core reports no lines above the screen, only that the
     *  alternate screen is up (Discord: tangcuyu). */
    @Test fun herdrCoreAlternateScreenTakesTheWheel() {
        assertTrue(AgentScreenFeed.wheelGoesToApp("claude", null, alt = true, sgrMouse = false))
        assertTrue("a full-screen TUI that asked for the mouse", AgentScreenFeed.wheelGoesToApp(null, null, alt = true, sgrMouse = true))
        assertFalse("pi without the mouse", AgentScreenFeed.wheelGoesToApp("pi", null, alt = true, sgrMouse = false))
        assertFalse("the main screen reads its history", AgentScreenFeed.wheelGoesToApp("claude", null, alt = false, sgrMouse = true))
        assertFalse("reported lines above win", AgentScreenFeed.wheelGoesToApp("claude", 120.0, alt = true, sgrMouse = true))
        assertTrue("herdr's own report", AgentScreenFeed.wheelGoesToApp("claude", 0.0, alt = false, sgrMouse = false))
    }

    @Test fun wheelReportsAreSgr() {
        assertEquals("\u001B[<64;40;12M\u001B[<64;40;12M", AgentScreenFeed.wheelReport(true, 2, 40, 12))
        assertEquals("\u001B[<65;1;1M", AgentScreenFeed.wheelReport(false, 1, 0, 0))
        assertEquals("", AgentScreenFeed.wheelReport(true, 0, 1, 1))
    }
}
