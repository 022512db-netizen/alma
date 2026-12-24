package me.yetone.alma.chat

import me.yetone.alma.support.JsonValue
import org.junit.Assert.*
import org.junit.Test
import java.time.Instant

/** A stream's flush redoes only the reply being written; the values match a full pass (postmortem/373). */
class ChatDerivedTest {
    private fun msg(id: String, role: MessageRole, parts: List<Part> = emptyList(), meta: String = "{}") = ChatMessage(
        id = id,
        threadId = "t1",
        role = role,
        parts = parts,
        metadata = MessageMetadata(JsonValue.parse(meta)!!),
        createdAt = Instant.EPOCH,
    )

    private fun tool(i: Int, state: String = "output-available") = Part(index = i, kind = PartKind.Tool, toolName = "Bash", toolCallId = "c$i", state = state)
    private fun text(i: Int, s: String) = Part(index = i, kind = PartKind.Text, text = s)
    private fun think(i: Int) = Part(index = i, kind = PartKind.Reasoning, text = "hm")

    private fun assertSame(a: ChatDerived.Values, b: ChatDerived.Values) {
        assertEquals(b.rowKeys, a.rowKeys)
        assertEquals(b.folds, a.folds)
        assertEquals(b.recoveryRepeats, a.recoveryRepeats)
        assertEquals(b.compactions, a.compactions)
        assertEquals(b.steerStates, a.steerStates)
        assertEquals(b.holdsWidget, a.holdsWidget)
    }

    private val history = listOf(
        msg("u1", MessageRole.User, listOf(text(0, "fix it"))),
        msg("a1", MessageRole.Assistant, listOf(think(0), tool(1), tool(2), text(3, "done"))),
        msg("u2", MessageRole.User, listOf(text(0, "again"))),
    )

    @Test fun streamedFlushesMatchAFullPass() {
        val d = ChatDerived()
        var parts = listOf<Part>()
        var list = history + msg("a2", MessageRole.Assistant, parts)
        assertSame(d.update(list, true, false), ChatDerived().update(list, true, false))
        val keys = d.update(list, true, false).rowKeys
        val steps = listOf(think(0), tool(1, "input-streaming"), tool(2), think(3), text(4, "ok"))
        for (p in steps) {
            parts = parts + p
            // As ThreadModel.replace does: a new list, every other message the same object.
            list = list.toMutableList().also { it[it.lastIndex] = msg("a2", MessageRole.Assistant, parts) }
            val v = d.update(list, true, false)
            assertSame(v, ChatDerived().update(list, true, false))
            assertTrue("row keys are kept, not rebuilt", v.rowKeys === keys)
        }
        assertNotNull(d.update(list, true, false).folds["u2"])
    }

    @Test fun theTurnEndingIsAFullPass() {
        val d = ChatDerived()
        val list = history + msg("a2", MessageRole.Assistant, listOf(tool(0)))
        d.update(list, true, false)
        assertSame(d.update(list, false, false), ChatDerived().update(list, false, false))
    }

    @Test fun anEarlierRowChangingIsAFullPass() {
        val d = ChatDerived()
        val list = history + msg("a2", MessageRole.Assistant, listOf(tool(0)))
        d.update(list, true, false)
        val edited = list.toMutableList().also { it[1] = msg("a1", MessageRole.Assistant, listOf(tool(0))) }
        assertFalse(ChatDerived.tailOnly(list, edited))
        assertSame(d.update(edited, true, false), ChatDerived().update(edited, true, false))
    }

    @Test fun aNewRowOrAUserTailIsNotAStreamedFlush() {
        val list = history + msg("a2", MessageRole.Assistant)
        assertFalse(ChatDerived.tailOnly(list, list + msg("u3", MessageRole.User)))
        assertFalse(ChatDerived.tailOnly(history, history.toMutableList().also { it[2] = msg("u2", MessageRole.User, listOf(text(0, "edit"))) }))
        assertFalse(ChatDerived.tailOnly(emptyList(), emptyList()))
    }

    private fun writing(vararg parts: Part, meta: String = "{}") = history + msg("a2", MessageRole.Assistant, parts.toList(), meta)
    private fun words(n: Int, state: String = "streaming") = Part(index = 1, kind = PartKind.Text, text = "word ".repeat(n), state = state)
    private fun samePage(a: List<ChatMessage>, b: List<ChatMessage>, wasOn: Boolean = true, isOn: Boolean = true) =
        ChatShape.equivalent(ChatShape(a, wasOn), ChatShape(b, isOn))

    /** More words in the reply being written are the same page (postmortem/436). */
    @Test fun moreWordsAreTheSamePage() {
        val t = tool(0)
        val a = writing(t, words(20))
        assertTrue(samePage(a, a))
        assertTrue(samePage(a, writing(t, words(40))))
    }

    @Test fun anythingElseIsAnotherPage() {
        val t = tool(0)
        val a = writing(t, words(20))
        assertFalse("the reply ended", samePage(a, writing(t, words(40)), isOn = false))
        assertFalse("not being written", samePage(a, writing(t, words(40)), wasOn = false, isOn = false))
        assertFalse("the text was finished", samePage(a, writing(t, words(20, "done"))))
        assertFalse("a part more", samePage(a, writing(t, words(20), tool(2))))
        assertFalse("the tool moved on", samePage(a, writing(tool(0, "input-streaming"), words(20))))
        assertFalse("its metadata", samePage(a, writing(t, words(20), meta = """{"x":1}""")))
        assertFalse("a message more", samePage(a, a + msg("u3", MessageRole.User, listOf(text(0, "and")))))
        assertFalse("its first words", samePage(writing(t, words(2)), writing(t, words(20))))
        assertFalse("another row", samePage(a, listOf(msg("u1", MessageRole.User, listOf(text(0, "edited")))) + writing(t, words(40)).drop(1)))
    }
}
