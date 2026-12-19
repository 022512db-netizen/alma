package me.yetone.alma.chat

import me.yetone.alma.support.JsonValue
import org.junit.Assert.*
import org.junit.Test
import java.time.Instant

/** One tap folds or opens every activity segment of a turn (Discord: lxcontract), as iOS's TurnFoldTests. */
class TurnFoldTest {
    private val a = TurnFold.Segment("a0", waitsOnApproval = false)
    private val b = TurnFold.Segment("a4", waitsOnApproval = false)

    @Test fun everyTurnWithABlockHasTheButton() {
        assertFalse(TurnFold.shows(emptyList()))
        // A lone call too: a turn without it read as a bug (Discord: lxcontract).
        assertTrue(TurnFold.shows(listOf(a)))
        assertTrue(TurnFold.shows(listOf(a, b)))
        assertNull(TurnFoldState().control(emptyList(), defaultOpen = false))
        assertNotNull(TurnFoldState().control(listOf(a), defaultOpen = false))
    }

    /** One segment of several calls: the usual turn (Discord: lxcontract). */
    @Test fun oneSegmentOfSeveralCallsHasTheButton() {
        val one = TurnFold.Segment("a0", waitsOnApproval = false, units = 3)
        assertTrue(TurnFold.shows(listOf(one)))
        assertNotNull(TurnFoldState().control(listOf(one), defaultOpen = false))
    }

    @Test fun aFinishedTurnOpensFoldedAndTheTapOpensItAll() {
        assertFalse(TurnFold.anyOpen(listOf(a, b), emptyMap(), defaultOpen = false))
        val open = TurnFold.toggled(listOf(a, b), emptyMap(), defaultOpen = false)
        assertEquals(mapOf("a0" to true, "a4" to true), open)
        assertTrue(TurnFold.anyOpen(listOf(a, b), open, defaultOpen = false))
    }

    @Test fun oneOpenSegmentMakesTheTapFoldThemAll() {
        assertEquals(mapOf("a0" to false, "a4" to false), TurnFold.toggled(listOf(a, b), mapOf("a4" to true), defaultOpen = false))
    }

    @Test fun whileTheTurnStreamsTheTapFoldsItsOpenRails() {
        val folded = TurnFold.toggled(listOf(a, b), emptyMap(), defaultOpen = true)
        assertEquals(mapOf("a0" to false, "a4" to false), folded)
        assertFalse(TurnFold.anyOpen(listOf(a, b), folded, defaultOpen = true))
    }

    @Test fun aSegmentWaitingOnApprovalStaysOpen() {
        val waiting = TurnFold.Segment("a4", waitsOnApproval = true)
        assertTrue(TurnFold.isOpen(waiting, mapOf("a4" to false), defaultOpen = false))
        // It can't fold, so the button still offers to open the rest.
        assertFalse(TurnFold.anyOpen(listOf(a, waiting), emptyMap(), defaultOpen = false))
    }

    @Test fun theButtonSnapsAndASegmentHeaderPutsTheMotionBack() {
        val state = TurnFoldState()
        val control = state.control(listOf(a, b), defaultOpen = false)!!
        assertFalse(control.anyOpen)
        control.toggle()
        assertTrue(state.instant)
        assertEquals(mapOf("a0" to true, "a4" to true), state.choices.toMap())
        assertTrue(state.control(listOf(a, b), defaultOpen = false)!!.anyOpen)

        state.set("a0", false)
        assertFalse(state.instant)
        assertEquals(false, state.choices["a0"])
        assertEquals(true, state.choices["a4"])
    }

    private val say = """{"type":"text","text":"ok"}"""
    private val think = """{"type":"reasoning","text":"hm","state":"done"}"""
    private val bash = """{"type":"tool-Bash","toolCallId":"c1","state":"output-available","input":{"command":"ls"}}"""
    private fun msg(id: String, role: MessageRole, vararg parts: String, meta: String = "{}") = ChatMessage(
        id = id,
        threadId = "t1",
        role = role,
        parts = parts.mapIndexed { i, p -> Part.from(JsonValue.parse(p)!!, i) },
        metadata = MessageMetadata(JsonValue.parse(meta)!!),
        createdAt = Instant.EPOCH,
    )

    /** The user message's button folds every reply up to the next user message. */
    @Test fun aTurnSpansItsReplies() {
        val ms = listOf(
            msg("u1", MessageRole.User, say), msg("a1", MessageRole.Assistant, think, say), msg("a2", MessageRole.Assistant, bash, say),
            msg("u2", MessageRole.User, say), msg("a3", MessageRole.Assistant, think, say),
        )
        val turns = TurnFold.turns(ms, generating = false)
        assertEquals(listOf("a1/a0", "a2/a0"), turns["u1"]?.map { it.id })
        assertEquals(listOf("a3/a0"), turns["u2"]?.map { it.id })
        assertTrue(TurnFold.shows(turns["u1"].orEmpty()))
        assertTrue(TurnFold.shows(turns["u2"].orEmpty()))
    }

    /** The turn still streaming has its button (Discord: lxcontract): open until folded, and the fold holds. */
    @Test fun theLiveTurnFolds() {
        val ms = listOf(msg("u1", MessageRole.User, say), msg("a1", MessageRole.Assistant, think, say, bash))
        val live = TurnFold.turns(ms, generating = true)["u1"].orEmpty()
        assertTrue(TurnFold.shows(live))
        assertTrue(live.all { it.openByDefault })
        assertTrue(TurnFold.anyOpen(live, emptyMap(), defaultOpen = false))
        val folded = TurnFold.toggled(live, emptyMap(), defaultOpen = false)
        assertFalse(TurnFold.anyOpen(live, folded, defaultOpen = false))
        assertTrue(TurnFold.turns(ms, generating = false)["u1"].orEmpty().none { it.openByDefault })
    }

    /** A room bot's live thinking reads folded until tapped (yetone, room "all"). */
    @Test fun aRoomBotsLiveTurnStaysFolded() {
        val bot = """{"botAuthor":{"botId":"bot_pm","slug":"pm","name":"PM"}}"""
        val ms = listOf(msg("u1", MessageRole.User, say), msg("a1", MessageRole.Assistant, think, say, meta = bot))
        val live = TurnFold.turns(ms, generating = true)["u1"].orEmpty()
        assertTrue(TurnFold.shows(live))
        assertTrue(live.none { it.openByDefault })
        assertFalse(TurnFold.anyOpen(live, emptyMap(), defaultOpen = false))
    }
}
