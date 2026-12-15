package me.yetone.alma.agents

import org.junit.Assert.assertEquals
import org.junit.Test

/** While a turn goes on, its last steps group keeps its latest steps in view,
 *  so the end of the chat doesn't fold and unfold with every call (Codex puts
 *  a message between each call, and the conversation bounced while it
 *  worked); the turn's earlier groups fold to their line. */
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
    fun theTurnStillGoingKeepsOnlyItsLastStepsGroup() {
        assertEquals(setOf("t3"), AgentChatGroup.held(codexTurn, working = true))
        // The ids are the groups' ids (k2 + t2 merge into k2).
        val groups = AgentChatGroup.grouping(codexTurn).filter { it.isSteps }.map { it.id }
        assertEquals(listOf("t0", "t1", "k2", "t3"), groups)
    }

    /** Contiguous thinking and tool calls fold into one unified steps group,
     *  while pure-thinking runs with no tools stay standalone thinking rows. */
    @Test
    fun thinkingAndToolsFoldIntoOneStepsGroup() {
        val turn = listOf(
            item("u0", HerdrChatItem.Kind.User),
            item("k0", HerdrChatItem.Kind.Thinking),
            item("t0", HerdrChatItem.Kind.Tool),
            item("t1", HerdrChatItem.Kind.Tool),
            item("k1", HerdrChatItem.Kind.Thinking),
            item("t2", HerdrChatItem.Kind.Tool),
            item("a0", HerdrChatItem.Kind.Assistant),
            item("k2", HerdrChatItem.Kind.Thinking),
            item("a1", HerdrChatItem.Kind.Assistant),
        )
        val groups = AgentChatGroup.grouping(turn)
        assertEquals(listOf("u0", "k0", "a0", "k2", "a1"), groups.map { it.id })
        assertEquals(listOf(listOf("k0", "t0", "t1", "k1", "t2")), groups.filter { it.isSteps }.map { g -> g.items.map { it.id } })
        assertEquals(false, groups.first { it.id == "k2" }.isSteps)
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
        assertEquals(setOf("t1"), AgentChatGroup.held(turn, working = true))
    }

    @Test
    fun aTurnWithoutStepsHoldsNothing() {
        val items = listOf(item("u", HerdrChatItem.Kind.User), item("a", HerdrChatItem.Kind.Assistant))
        assertEquals(emptySet<String>(), AgentChatGroup.held(items, working = true))
        assertEquals(emptySet<String>(), AgentChatGroup.held(emptyList(), working = true))
    }

    /** Every thinking item inside a steps group carries timing context (both
     *  leading index 0 via group.prevTime and middle thoughts via the preceding
     *  step) to render its per-thought toggle header. */
    @Test
    fun stepGroupThinkingLabelsAndPrevTime() {
        val base = java.time.Instant.ofEpochSecond(1_700_000_000L)
        fun timed(id: String, kind: HerdrChatItem.Kind, secs: Long) = HerdrChatItem(
            id = id,
            kind = kind,
            text = "t",
            images = emptyList(),
            tool = if (kind == HerdrChatItem.Kind.Tool) tool(id, true) else null,
            queued = false,
            time = base.plusSeconds(secs),
        )

        val u0 = timed("u0", HerdrChatItem.Kind.User, 0)
        val k0 = timed("k0", HerdrChatItem.Kind.Thinking, 5)
        val t0 = timed("t0", HerdrChatItem.Kind.Tool, 7)
        val k1 = timed("k1", HerdrChatItem.Kind.Thinking, 11)
        val t1 = timed("t1", HerdrChatItem.Kind.Tool, 12)

        val groups = AgentChatGroup.grouping(listOf(u0, k0, t0, k1, t1))
        assertEquals(2, groups.size)
        val steps = groups[1]
        assertEquals(true, steps.isSteps)
        assertEquals(u0.time, steps.prevTime)
        assertEquals(5, StepsSummary.thoughtSeconds(k0, steps.prevTime))
        assertEquals(4, StepsSummary.thoughtSeconds(k1, t0.time))
        assertEquals(null, StepsSummary.thoughtSeconds(k0, null))
        assertEquals("Thought for 5s", StepsSummary.thoughtLabel(k0, steps.prevTime, live = false))
        assertEquals("Thought for 4s", StepsSummary.thoughtLabel(k1, t0.time, live = false))
        assertEquals("Thinking", StepsSummary.thoughtLabel(k1, t0.time, live = true))
        assertEquals("Thought", StepsSummary.thoughtLabel(k0, null, live = false))
    }

    /** A run of steps takes from the item before it to the agent's next
     *  words (a recap between them aside), or to its last call when the
     *  turn ends on one. */
    @Test
    fun aStepsRunKnowsHowLongItTook() {
        val t0 = java.time.Instant.parse("2026-12-16T05:00:00Z")
        fun at(id: String, kind: HerdrChatItem.Kind, s: Long) = item(id, kind).copy(time = t0.plusSeconds(s))
        val turn = listOf(
            at("u0", HerdrChatItem.Kind.User, 0),
            at("k0", HerdrChatItem.Kind.Thinking, 4),
            at("t0", HerdrChatItem.Kind.Tool, 5),
            at("t1", HerdrChatItem.Kind.Tool, 30),
            at("a0", HerdrChatItem.Kind.Assistant, 72),
            at("t2", HerdrChatItem.Kind.Tool, 80),
            at("r0", HerdrChatItem.Kind.Recap, 500),
            at("a1", HerdrChatItem.Kind.Assistant, 95),
            at("t3", HerdrChatItem.Kind.Tool, 100),
            at("u1", HerdrChatItem.Kind.User, 4000),
        )
        val spans = AgentChatGroup.grouping(turn).filter { it.isSteps }.associate { it.id to it.span?.seconds }
        assertEquals(mapOf("k0" to 72L, "t2" to 23L, "t3" to 5L), spans)
        assertEquals("1m 12s", AgentTurnEnd.duration(java.time.Duration.ofSeconds(72)))
    }
}
