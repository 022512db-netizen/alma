package me.yetone.alma.chat

import me.yetone.alma.support.JsonValue
import org.junit.Assert.*
import org.junit.Test
import java.io.File

/**
 * Runs the shared cross-client DeltaAccumulator contract fixture
 * (`shared/lib/__fixtures__/deltaAccumulator.cases.json`) used identically by
 * Desktop (Go) and iOS (Swift).
 */
class DeltaContractTest {
    private fun partType(p: Part): String =
        p.raw["type"]?.string?.takeIf { it.isNotEmpty() } ?: when (val k = p.kind) {
            PartKind.Text -> "text"
            PartKind.Reasoning -> "reasoning"
            PartKind.File -> "file"
            PartKind.StepStart -> "step-start"
            PartKind.Tool -> "tool"
            is PartKind.Other -> k.type
        }

    private fun assertState(label: String, acc: DeltaAccumulator, spec: JsonValue) {
        spec["hasGap"]?.bool?.let { assertEquals("$label: hasGap", it, acc.hasGap) }
        spec["pendingCount"]?.int?.let { assertEquals("$label: pendingCount", it, acc.pendingCount) }
        val wantParts = spec["parts"]?.array ?: return
        val got = acc.message.parts
        assertEquals("$label: parts count", wantParts.size, got.size)
        for (i in wantParts.indices) {
            val g = got[i]
            val w = wantParts[i]
            w["type"]?.string?.let { assertEquals("$label: part[$i].type", it, partType(g)) }
            assertEquals("$label: part[$i].text", w["text"]?.string ?: "", g.text)
            w["state"]?.string?.let { assertEquals("$label: part[$i].state", it, g.state) }
            w["toolCallId"]?.string?.let { assertEquals("$label: part[$i].toolCallId", it, g.toolCallId) }
        }
    }

    @Test
    fun sharedDeltaContractCases() {
        val file = generateSequence(File("").absoluteFile) { it.parentFile }
            .map { File(it, "shared/lib/__fixtures__/deltaAccumulator.cases.json") }
            .first { it.exists() }
        val root = JsonValue.parse(file.readText())!!
        val cases = root["cases"]!!.array!!
        assertTrue(cases.isNotEmpty())
        for (c in cases) {
            val name = c["name"]?.string ?: "?"
            val initial = ChatMessage.from(c["initial"]) ?: fail("$name: invalid initial") as Nothing
            val acc = DeltaAccumulator(initial)
            (c["steps"]?.array ?: emptyList()).forEachIndexed { idx, step ->
                when (val op = step["op"]?.string) {
                    "apply" -> {
                        val deltas = (step["deltas"]?.array ?: emptyList()).mapNotNull { MessageDelta.from(it) }
                        acc.apply(deltas)
                    }
                    "reconcile" -> {
                        val snap = ChatMessage.from(step["snapshot"]) ?: fail("$name[$idx]: invalid snapshot") as Nothing
                        acc.reconcile(snap, authoritative = step["authoritative"]?.bool ?: false)
                    }
                    "assert" -> assertState("$name[$idx]", acc, step)
                    else -> fail("$name[$idx]: unknown op $op")
                }
            }
            c["expect"]?.let { assertState("$name: final", acc, it) }
        }
    }
}
