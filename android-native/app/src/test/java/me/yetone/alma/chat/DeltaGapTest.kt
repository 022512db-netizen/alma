package me.yetone.alma.chat

import me.yetone.alma.support.JsonValue
import org.junit.Assert.*
import org.junit.Test

/**
 * A delta lost while the socket was down left every later one waiting
 * behind the gap: the Thought stopped at its first token and the tool rows
 * spun for the rest of the turn. A fetched snapshot now steps over it.
 */
class DeltaGapTest {
    private fun delta(seq: Int, text: String) =
        MessageDelta.from(JsonValue.parse("""{"type":"text_append","seq":$seq,"partIndex":0,"text":"$text"}""")!!)!!

    private fun message(reasoning: String) = ChatMessage.from(
        JsonValue.parse("""{"id":"m1","threadId":"t1","message":{"role":"assistant","parts":[{"type":"reasoning","text":"$reasoning","state":"streaming"}]}}"""),
    )!!

    @Test fun fetchedSnapshotStepsOverALostDelta() {
        val acc = DeltaAccumulator(message("Let"))
        assertTrue(acc.apply(listOf(delta(1, " me"))))
        // seq 2 never arrives.
        for (s in 3..22) acc.apply(listOf(delta(s, " x")))
        assertEquals("Let me", acc.message.parts[0].text)
        assertTrue(acc.isStalled)

        acc.reconcile(message("Let me think x x"), authoritative = true)
        assertFalse(acc.isStalled)
        assertTrue(acc.apply(listOf(delta(23, " more"))))
        assertEquals("Let me think x x more", acc.message.parts[0].text)
    }

    @Test fun shortReorderingIsNotAStall() {
        val acc = DeltaAccumulator(message(""))
        acc.apply(listOf(delta(1, "a")))
        acc.apply(listOf(delta(3, "c")))
        assertFalse(acc.isStalled)
        acc.apply(listOf(delta(2, "b")))
        assertEquals("abc", acc.message.parts[0].text)
    }
}
