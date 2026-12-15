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

    private fun reading(state: String) = ChatMessage.from(
        JsonValue.parse("""{"id":"m1","threadId":"t1","message":{"role":"assistant","parts":[{"type":"text","text":"Looking","state":"done"},{"type":"tool-Read","toolCallId":"c1","state":"$state","input":{"file_path":"a.rs"}}]}}"""),
    )!!

    private fun finished(seq: Int) =
        MessageDelta.from(JsonValue.parse("""{"type":"tool_output_set","seq":$seq,"partIndex":1,"state":"output-available","output":"ok"}""")!!)!!

    /** Discord (tangcuyu): Read rows stayed on "Reading" for the rest of the turn. */
    @Test fun aLaggingSnapshotDoesNotPutAFinishedToolBackToRunning() {
        val acc = DeltaAccumulator(reading("input-available"))
        assertTrue(acc.apply(listOf(delta(1, "!"))))
        assertTrue(acc.apply(listOf(finished(2))))
        assertEquals("output-available", acc.message.parts[1].state)
        // message_updated carries the database copy, written a beat behind.
        acc.reconcile(reading("input-available"), authoritative = false)
        assertEquals("output-available", acc.message.parts[1].state)
        acc.reconcile(reading("input-available"), authoritative = true)
        assertEquals("output-available", acc.message.parts[1].state)
    }

    @Test fun aGapResyncKeepsAResultTheSnapshotHasNotCaughtUpTo() {
        val acc = DeltaAccumulator(reading("input-available"))
        acc.apply(listOf(delta(1, "!")))
        // seq 2 is lost; the tool finishes after it.
        acc.apply(listOf(finished(3)))
        for (s in 4..22) acc.apply(listOf(delta(s, "")))
        assertEquals("input-available", acc.message.parts[1].state)
        assertTrue(acc.isStalled)
        acc.reconcile(reading("input-available"), authoritative = true)
        assertEquals("output-available", acc.message.parts[1].state)
        assertFalse(acc.isStalled)
    }

    /** Discord (Asty): message_added was lost, so only deltas came; the fetched row is the base. */
    @Test fun aRowFetchedAfterAMissedAddContinuesTheStream() {
        val early = (1..20).map { delta(it, " x") }
        val acc = DeltaAccumulator(message("Let me"))
        acc.adopt(early, message("Let me x x"))
        assertFalse(acc.isStalled)
        assertEquals("Let me x x", acc.message.parts[0].text)
        assertFalse(acc.apply(listOf(delta(20, " dup"))))
        assertTrue(acc.apply(listOf(delta(21, " more"))))
        assertEquals("Let me x x more", acc.message.parts[0].text)
    }

    /** Discord (tangcuyu): tool_output_set and reconcile must preserve ACP async flags. */
    @Test fun toolOutputSetAndReconcilePreserveACPFlags() {
        val initial = ChatMessage.from(
            JsonValue.parse("""{"id":"m1","threadId":"t1","message":{"role":"assistant","parts":[{"type":"tool-Task","toolCallId":"c1","state":"input-available","input":{"description":"Explore"}}]}}"""),
        )!!
        val acc = DeltaAccumulator(initial)
        val launchDelta = MessageDelta.from(
            JsonValue.parse("""{"type":"tool_output_set","seq":1,"partIndex":0,"state":"output-available","output":"Async agent launched.","asyncAgentLaunched":true,"parentToolCallId":"root-1"}""")!!,
        )!!
        assertTrue(acc.apply(listOf(launchDelta)))
        assertEquals(true, acc.message.parts[0].raw["asyncAgentLaunched"]?.bool)
        assertEquals("root-1", acc.message.parts[0].raw["parentToolCallId"]?.string)
        assertTrue(SubagentCall(acc.message.parts[0]).isAsyncLaunch)

        // A lagging snapshot without the flags must not strip them.
        val lagging = ChatMessage.from(
            JsonValue.parse("""{"id":"m1","threadId":"t1","message":{"role":"assistant","parts":[{"type":"tool-Task","toolCallId":"c1","state":"output-available","input":{"description":"Explore"},"output":"Async agent launched."}]}}"""),
        )!!
        acc.reconcile(lagging, authoritative = true)
        assertEquals(true, acc.message.parts[0].raw["asyncAgentLaunched"]?.bool)
        assertEquals("root-1", acc.message.parts[0].raw["parentToolCallId"]?.string)
    }
}
