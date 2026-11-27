package me.yetone.alma.threads

import me.yetone.alma.agents.AgentRoute
import me.yetone.alma.personal.PersonalRoute
import org.junit.Assert.assertEquals
import org.junit.Test

/** Alma's home → Chats → herdr: Back returns to Chats, not home (Discord: tangcuyu). */
class AgentsPathTest {
    @Test fun herdrOpensOverTheChatListOnAPersonalHome() {
        assertEquals(listOf(PersonalRoute.THREADS, AgentRoute.HOME), agentsPath(listOf(PersonalRoute.THREADS), overList = true))
    }

    @Test fun withTheListAsRootHerdrTakesTheStack() {
        assertEquals(listOf(AgentRoute.HOME), agentsPath(emptyList(), overList = false))
        assertEquals(listOf(AgentRoute.HOME), agentsPath(listOf("t1"), overList = false))
        assertEquals(listOf(AgentRoute.HOME), agentsPath(listOf(PersonalRoute.THREADS), overList = false))
    }
}
