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
        assertEquals(setOf("t1", "t2", "t3"), AgentChatGroup.held(codexTurn, working = true))
        // The ids are the groups' ids.
        val groups = AgentChatGroup.grouping(codexTurn).filter { it.isSteps }.map { it.id }
        assertEquals(listOf("t0", "t1", "t2", "t3"), groups)
    }

    /** Thinking stands between the calls, not folded in with them (Orz_C on X). */
    @Test
    fun thinkingIsNotFoldedIntoTheCalls() {
        val turn = listOf(
            item("u0", HerdrChatItem.Kind.User),
            item("k0", HerdrChatItem.Kind.Thinking),
            item("t0", HerdrChatItem.Kind.Tool),
            item("t1", HerdrChatItem.Kind.Tool),
            item("k1", HerdrChatItem.Kind.Thinking),
            item("t2", HerdrChatItem.Kind.Tool),
            item("a0", HerdrChatItem.Kind.Assistant),
        )
        assertEquals(listOf("u0", "k0", "t0", "k1", "t2", "a0"), AgentChatGroup.grouping(turn).map { it.id })
        assertEquals(listOf(listOf("t0", "t1"), listOf("t2")), AgentChatGroup.grouping(turn).filter { it.isSteps }.map { g -> g.items.map { it.id } })
        assertEquals("Reading the diff first. Then the tests.", thinkingPreview("**Reading** the diff first.\n\n  Then the tests.\n"))
    }

    @Test
    fun nothingIsHeldOnceTheTurnEnds() {
        assertEquals(emptySet<String>(), AgentChatGroup.held(codexTurn, working = false))
    }

    /** The pane turns working a moment before the message sent reaches the
     *  transcript. The turn before stays finished all along: its footer and
     *  its folded steps don't go and come back when the message lands. */
    @Test
    fun aMessageSentWhileIdleKeepsTheTurnBeforeFinished() {
        val done = listOf(item("u0", HerdrChatItem.Kind.User), item("t0", HerdrChatItem.Kind.Tool),
            item("a0", HerdrChatItem.Kind.Assistant), item("t1", HerdrChatItem.Kind.Tool))
        val pending = item("sending-1", HerdrChatItem.Kind.User)
        assertEquals(setOf("a0"), AgentTurnEnd.ends(done, working = false).keys)

        val picking = AgentChatGroup.turn(done, listOf(pending), setOf(pending.id))
        assertEquals(setOf("a0"), AgentTurnEnd.ends(picking, working = true).keys)
        assertEquals(emptySet<String>(), AgentChatGroup.held(picking, working = true))

        val after = AgentChatGroup.turn(done + item("u1", HerdrChatItem.Kind.User), emptyList(), setOf(pending.id))
        assertEquals(setOf("a0"), AgentTurnEnd.ends(after, working = true).keys)
        assertEquals(emptySet<String>(), AgentChatGroup.held(after, working = true))
    }

    /** Sent while the agent works, the message waits in its queue: the turn
     *  going on stays open. */
    @Test
    fun aMessageSentMidTurnLeavesTheTurnOpen() {
        val going = listOf(item("u0", HerdrChatItem.Kind.User), item("t0", HerdrChatItem.Kind.Tool),
            item("a0", HerdrChatItem.Kind.Assistant), item("t1", HerdrChatItem.Kind.Tool))
        val turn = AgentChatGroup.turn(going, listOf(item("sending-1", HerdrChatItem.Kind.User)), emptySet())
        assertEquals(0, AgentTurnEnd.ends(turn, working = true).size)
        assertEquals(setOf("t0", "t1"), AgentChatGroup.held(turn, working = true))
    }

    @Test
    fun aTurnWithoutStepsHoldsNothing() {
        val items = listOf(item("u", HerdrChatItem.Kind.User), item("a", HerdrChatItem.Kind.Assistant))
        assertEquals(emptySet<String>(), AgentChatGroup.held(items, working = true))
        assertEquals(emptySet<String>(), AgentChatGroup.held(emptyList(), working = true))
    }
}
