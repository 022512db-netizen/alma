package me.yetone.alma.chat

import me.yetone.alma.support.JsonValue
import org.junit.Assert.*
import org.junit.Test
import java.io.File
import java.time.Instant

/**
 * postmortem/364: per-message UI identity is the send identity ([sendKey]),
 * never the raw id. The id changes when the server's row takes the sent
 * bubble's place; a row keyed by it is composed again from scratch and loses
 * what it held (remembered state, an appear animation, its place in the
 * list). On the desktop that replayed the sent bubble's float-in, regressing
 * again and again; in herdr's chat here it faded the sent row out (ebec0e8a7).
 */
class RowKeysTest {
    private fun msg(id: String, role: MessageRole = MessageRole.User, meta: String = "{}") = ChatMessage(
        id = id,
        threadId = "t1",
        role = role,
        parts = listOf(Part.from(JsonValue.parse("""{"type":"text","text":"$id"}""")!!)),
        metadata = MessageMetadata(JsonValue.parse(meta)!!),
        createdAt = Instant.EPOCH,
    )

    @Test fun theEchoKeepsTheSentRowsKey() {
        val ledger = ThreadLedger()
        val list = mutableListOf(msg("t1--u0"), msg("t1--a0", MessageRole.Assistant))
        ledger.merge(ChatMessage.optimistic("optimistic-1", "t1", "hello", emptyList()), list)
        val sent = RowKeys.of(list)
        assertEquals("optimistic-1", sent.last())

        ledger.merge(msg("t1--u1", meta = """{"optimisticId":"optimistic-1"}"""), list)
        assertEquals(listOf("t1--u0", "t1--a0", "t1--u1"), list.map { it.id })
        assertEquals("the server's row is the same row", sent, RowKeys.of(list))
        // A later fetch carries the optimisticId the server kept.
        val fetched = listOf(msg("t1--u0"), msg("t1--a0", MessageRole.Assistant), msg("t1--u1", meta = """{"optimisticId":"optimistic-1"}"""))
        assertEquals(sent, RowKeys.of(fetched))
    }

    @Test fun keysNeverRepeat() {
        val keys = RowKeys.of(listOf(
            msg("optimistic-1"),
            msg("t1--u1", meta = """{"optimisticId":"optimistic-1"}"""),
            msg("t1--u2", meta = """{"optimisticId":"t1--u3"}"""),
            msg("t1--u3"),
        ))
        assertEquals(listOf("optimistic-1", "t1--u1", "t1--u3", "t1--u3#3"), keys)
        assertEquals(keys.size, keys.toSet().size)
    }

    /** The chat list never goes back to id-keyed rows. */
    @Test fun chatListRowsAreKeyedBySend() {
        val src = File("src/main/java/me/yetone/alma/chat/ChatView.kt").readText()
        assertFalse("chat rows are keyed by RowKeys (postmortem/364)", src.contains("key = { it.id }"))
        assertFalse("a chat row's identity is its send key, not its id (postmortem/364)", src.contains("key(m.id)"))
        // Derived once per change of the list (ChatDerived, postmortem/373).
        assertTrue(src.contains("val rowKeys = derived.rowKeys"))
        assertTrue(File("src/main/java/me/yetone/alma/chat/ChatDerived.kt").readText().contains("RowKeys.of(messages)"))
    }
}
