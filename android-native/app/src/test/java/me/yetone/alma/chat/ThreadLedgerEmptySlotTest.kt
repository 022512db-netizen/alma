package me.yetone.alma.chat

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Test
import java.time.Instant

/** An empty `slotId` string must never match other rows and truncate the list. */
class ThreadLedgerEmptySlotTest {
    private fun msg(id: String, role: MessageRole, slotId: String) = ChatMessage(
        id = id,
        threadId = "t1",
        role = role,
        parts = listOf(Part.from(JsonValue.parse("""{"type":"text","text":"$id"}""")!!)),
        metadata = MessageMetadata(JsonValue.parse("""{"slotId":"$slotId"}""")!!),
        createdAt = Instant.EPOCH,
    )

    @Test fun emptySlotIdDoesNotTruncateMessageList() {
        val ledger = ThreadLedger()
        val list = mutableListOf(
            msg("u1", MessageRole.User, ""),
            msg("a1", MessageRole.Assistant, ""),
        )
        ledger.merge(msg("u2", MessageRole.User, ""), list)
        assertEquals(listOf("u1", "a1", "u2"), list.map { it.id })
    }
}
