package me.yetone.alma.chat

import me.yetone.alma.support.JsonValue
import org.junit.Assert.*
import org.junit.Test

/**
 * Discord (Lifesign, tangcuyu): the link was saturated through long turns.
 * A reply stuck behind a lost delta was refetched every 3 s until the turn
 * ended, because the fetched copy never reached its accumulator — the
 * ledger keeps the live row for a message still streaming — so the gap
 * never closed.
 */
class GapResyncTest {
    @Test fun repeatedGapsBackOff() {
        var t = 0L
        val g = GapResync { t }
        assertTrue(g.due("m"))
        t = 2_000; assertFalse(g.due("m"))
        t = 3_000; assertTrue(g.due("m"))
        t = 7_000; assertFalse(g.due("m")) // now waits 6 s
        t = 9_000; assertTrue(g.due("m"))
        var fired = 3
        // Ten more minutes of a stuck stream: at most one a minute once backed off.
        while (t < 609_000) { t += 1_000; if (g.due("m")) fired++ }
        assertTrue("fired $fired", fired <= 3 + 3 + 10)
    }

    private fun delta(seq: Int, text: String) =
        MessageDelta.from(JsonValue.parse("""{"type":"text_append","seq":$seq,"partIndex":0,"text":"$text"}""")!!)!!

    private fun message(text: String) = ChatMessage.from(
        JsonValue.parse("""{"id":"m1","threadId":"t1","message":{"role":"assistant","parts":[{"type":"text","text":"$text","state":"streaming"}]}}"""),
    )!!

    @Test fun reconcilingWithTheLiveRowNeverClosesTheGap() {
        val acc = DeltaAccumulator(message("a"))
        acc.apply(listOf(delta(1, "b")))
        for (s in 3..22) acc.apply(listOf(delta(s, "x")))
        assertTrue(acc.isStalled)
        // What the old refetch handed it: its own (live) message, not authoritative.
        acc.reconcile(acc.message, authoritative = false)
        assertTrue(acc.isStalled)
        // The server's copy, as a gap refetch now passes it.
        acc.reconcile(message("abcxx"), authoritative = true)
        assertFalse(acc.isStalled)
    }
}
