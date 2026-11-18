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
        assertEquals(false, "tree" in omp)
        assertEquals(emptyList<AgentCommand>(), AgentCommand.builtIn("pi"))
    }
}
