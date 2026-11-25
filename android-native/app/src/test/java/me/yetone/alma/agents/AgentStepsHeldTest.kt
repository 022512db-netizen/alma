package me.yetone.alma.agents

import org.junit.Assert.assertEquals
import org.junit.Test

/** While a turn goes on, its steps groups keep their latest steps in view, so
 *  the end of the chat doesn't fold and unfold with every call (Codex puts a
 *  message between each call, and the conversation bounced while it worked). */
class AgentStepsHeldTest {
    private fun tool(id: String, done: Boolean) = HerdrToolCall(id, "exec_command", null, emptyMap(), null, emptyList(), false, done)

    private fun item(id: String, kind: HerdrChatItem.Kind, done: Boolean = true, queued: Boolean = false) =
        HerdrChatItem(id, kind, "t", emptyList(), if (kind == HerdrChatItem.Kind.Tool) tool(id, done) else null, queued = queued)

    private val codexTurn = listOf(
        item("u0", HerdrChatItem.Kind.User),
        item("t0", HerdrChatItem.Kind.Tool),
        item("a0", HerdrChatItem.Kind.Assistant),
        item("u1", HerdrChatItem.Kind.User),
        item("a1", HerdrChatItem.Kind.Assistant),
        item("t1", HerdrChatItem.Kind.Tool),
        item("a2", HerdrChatItem.Kind.Assistant),
        item("k2", HerdrChatItem.Kind.Thinking),
        item("t2", HerdrChatItem.Kind.Tool),
        item("u2", HerdrChatItem.Kind.User, queued = true),
        item("t3", HerdrChatItem.Kind.Tool),
    )

    @Test
    fun theTurnStillGoingKeepsEveryStepsGroup() {
        assertEquals(setOf("t1", "k2", "t3"), AgentChatGroup.held(codexTurn, working = true))
        // The ids are the groups' ids.
        val groups = AgentChatGroup.grouping(codexTurn).filter { it.isSteps }.map { it.id }
        assertEquals(listOf("t0", "t1", "k2", "t3"), groups)
    }

    @Test
    fun nothingIsHeldOnceTheTurnEnds() {
        assertEquals(emptySet<String>(), AgentChatGroup.held(codexTurn, working = false))
    }

    @Test
    fun aTurnWithoutStepsHoldsNothing() {
        val items = listOf(item("u", HerdrChatItem.Kind.User), item("a", HerdrChatItem.Kind.Assistant))
        assertEquals(emptySet<String>(), AgentChatGroup.held(items, working = true))
        assertEquals(emptySet<String>(), AgentChatGroup.held(emptyList(), working = true))
    }
}
