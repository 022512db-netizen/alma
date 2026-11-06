package me.yetone.alma.chat

import me.yetone.alma.support.JsonValue
import org.junit.Assert.*
import org.junit.Test
import java.time.Instant

class CompactionHealTest {
    private fun msg(id: String, meta: String = "{}") = ChatMessage(
        id = id,
        threadId = "t1",
        role = MessageRole.Assistant,
        parts = emptyList(),
        metadata = MessageMetadata(JsonValue.parse(meta)!!),
        createdAt = Instant.EPOCH,
    )

    private val oldDivider = msg("compaction-1", """{"isCompactionIndicator":true,"originalTokens":300,"compactedTokens":100}""")
    private val newDivider = msg("compaction-2", """{"isCompactionIndicator":true,"originalTokens":250000,"compactedTokens":56900}""")

    @Test fun aDividerThatWasNotThereWhenCompactionBeganEndsIt() {
        val before = listOf(msg("a"), oldDivider, msg("b"))
        val baseline = CompactionHeal.indicatorIds(before)
        assertEquals(setOf("compaction-1"), baseline)
        assertNull(CompactionHeal.finishedBy(baseline, before))

        val after = before + newDivider
        val done = CompactionHeal.finishedBy(baseline, after)
        assertEquals("compaction-2", done?.id)
        assertEquals(193_100, CompactionHeal.savedTokens(done!!))
    }

    @Test fun noBaselineProvesNothing() {
        assertNull(CompactionHeal.finishedBy(null, listOf(oldDivider, newDivider)))
    }

    @Test fun anOldDividerDroppedFromTheSnapshotDoesNotEndIt() {
        val baseline = CompactionHeal.indicatorIds(listOf(oldDivider))
        assertNull(CompactionHeal.finishedBy(baseline, listOf(msg("a"))))
    }

    @Test fun snapshotCompactingField() {
        val idle = JsonValue.parse("""{"ids":[],"compacting":[]}""")!!
        val busy = JsonValue.parse("""{"ids":["t1"],"compacting":["t1"]}""")!!
        val legacy = JsonValue.parse("""{"ids":["t1"]}""")!!
        assertEquals(false, CompactionHeal.snapshotSaysCompacting(idle, "t1"))
        assertEquals(true, CompactionHeal.snapshotSaysCompacting(busy, "t1"))
        assertEquals(false, CompactionHeal.snapshotSaysCompacting(busy, "t2"))
        assertNull(CompactionHeal.snapshotSaysCompacting(legacy, "t1"))
    }

    @Test fun savedTokensNeverNegativeOrMissing() {
        assertEquals(0, CompactionHeal.savedTokens(msg("x", """{"isCompactionIndicator":true}""")))
        assertEquals(0, CompactionHeal.savedTokens(msg("x", """{"isCompactionIndicator":true,"originalTokens":1,"compactedTokens":5}""")))
    }
}
