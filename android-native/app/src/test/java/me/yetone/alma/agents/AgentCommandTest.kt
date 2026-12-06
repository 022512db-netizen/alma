package me.yetone.alma.agents

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** The composer's "/" list, as on iOS. */
class AgentCommandTest {
    @Test fun slashQueryWhileTheNameIsTyped() {
        assertEquals("", AgentCommand.slashQuery("/"))
        assertEquals("com", AgentCommand.slashQuery("/com"))
        assertNull(AgentCommand.slashQuery("/compact now"))
        assertNull(AgentCommand.slashQuery("hi"))
    }

    @Test fun startsBeforeContains() {
        val all = listOf("review", "skill:view", "compact", "vibe").map { AgentCommand(it, "") }
        assertEquals(listOf("vibe", "review", "skill:view"), AgentCommand.matching("vi", all).map { it.name })
        assertEquals(all, AgentCommand.matching("", all))
    }

    @Test fun builtInsAreTheAgents() {
        assertEquals("clear", AgentCommand.builtIn("claude")[1].name)
        assertEquals("new", AgentCommand.builtIn("codex")[1].name)
        val omp = AgentCommand.builtIn("omp").map { it.name }
        assertEquals(listOf("model", "new", "clear", "compact", "handoff"), omp.take(5))
        assertEquals("quit", omp.last())
        assertEquals(true, "tree" in omp) // answered on the pane's screen since dda40b995
        val pi = AgentCommand.builtIn("pi").map { it.name }
        assertEquals(listOf("model", "thinking", "new"), pi.take(3))
        assertEquals("quit", pi.last())
        assertEquals(false, "tree" in pi)
        assertEquals(emptyList<AgentCommand>(), AgentCommand.builtIn("agy"))
    }

    @Test fun inChineseWhenThePhoneIs() {
        val was = java.util.Locale.getDefault()
        try {
            java.util.Locale.setDefault(java.util.Locale.SIMPLIFIED_CHINESE)
            assertEquals("选择模型", AgentCommand.builtIn("claude").first { it.name == "model" }.description)
            assertEquals("退出 omp", AgentCommand.builtIn("omp").last().description)
            java.util.Locale.setDefault(java.util.Locale.US)
            assertEquals("Quit omp", AgentCommand.builtIn("omp").last().description)
        } finally {
            java.util.Locale.setDefault(was)
        }
    }
}
