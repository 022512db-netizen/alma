package me.yetone.alma.agents

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

/** The phone applies the Mac's topology deltas (/ws/herdr?delta=1) and ends
 *  at the Mac's snapshot; a delta that doesn't fit is refused, so the socket
 *  redials for a whole one. */
class HerdrSnapshotDeltaTest {
    /** The chain the Mac's diff made (electron/herdr/snapshotDelta.test.ts writes it). */
    @Test
    fun fixtureChainEndsAtTheMacsSnapshot() {
        val file = generateSequence(File("").absoluteFile) { it.parentFile }
            .map { File(it, "desktop-native/internal/herdr/testdata/snapshot_deltas.json") }
            .first { it.exists() }
        val fixture = JsonValue.parse(file.readText())!!
        val deltas = fixture["deltas"]!!.array!!
        assertTrue(deltas.size >= 30)
        var s = fixture["start"]!!
        deltas.forEachIndexed { i, d ->
            if (d.isNull) return@forEachIndexed
            val next = HerdrSnapshotDelta.apply(d, s)
            assertNotNull("delta $i refused", next)
            s = next!!
        }
        assertEquals(fixture["end"], s)
    }

    @Test
    fun refusesWhatDoesNotFit() {
        fun pane(id: String) = JsonValue.Obj(mapOf("pane_id" to JsonValue.Str(id)))
        fun strs(vararg s: String) = JsonValue.Arr(s.map { JsonValue.Str(it) })
        fun lists(key: String, vararg d: Pair<String, JsonValue>) =
            JsonValue.Obj(mapOf("lists" to JsonValue.Obj(mapOf(key to JsonValue.Obj(d.toMap())))))
        val prev = JsonValue.Obj(mapOf("panes" to JsonValue.Arr(listOf(pane("a"), pane("b"))), "focused_pane_id" to JsonValue.Str("a")))
        mapOf(
            "new entry without order" to lists("panes", "upsert" to JsonValue.Arr(listOf(pane("c")))),
            "order repeats" to lists("panes", "order" to strs("a", "a")),
            "order names a stranger" to lists("panes", "order" to strs("a", "z")),
            "unknown list" to lists("nope", "remove" to strs("a")),
            "upsert without id" to lists("panes", "upsert" to JsonValue.Arr(listOf(JsonValue.Obj(emptyMap())))),
        ).forEach { (name, d) -> assertNull(name, HerdrSnapshotDelta.apply(d, prev)) }
        val next = HerdrSnapshotDelta.apply(
            JsonValue.Obj(
                mapOf(
                    "unset" to strs("focused_pane_id"),
                    "lists" to JsonValue.Obj(mapOf("panes" to JsonValue.Obj(mapOf("upsert" to JsonValue.Arr(listOf(pane("c"))), "remove" to strs("a"), "order" to strs("c", "b"))))),
                ),
            ),
            prev,
        )
        assertEquals(JsonValue.Obj(mapOf("panes" to JsonValue.Arr(listOf(pane("c"), pane("b"))))), next)
    }
}
