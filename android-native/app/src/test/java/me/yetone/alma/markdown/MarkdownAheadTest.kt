package me.yetone.alma.markdown

import me.yetone.alma.chat.ChatMessage
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Test

/** The end of a chat is parsed before it is drawn; what is far above it is not. */
class MarkdownAheadTest {
    private fun msg(id: String, role: String, text: String) = ChatMessage.from(
        JsonValue.parse(
            """{"id":"$id","threadId":"t1","createdAt":"2026-12-24T09:00:00Z",
               "message":{"role":"$role","parts":[{"type":"text","text":"$text"}]},"metadata":{"slotId":"s-$id"}}""",
        ),
    )!!

    @Test fun theLastRepliesAreParsedAndDrawnFromThatParse() {
        val all = (1..12).map { if (it % 2 == 1) msg("u$it", "user", "ahead ask $it") else msg("a$it", "assistant", "ahead reply $it with **words**") }
        MarkdownAhead.conversation(all)
        for (i in listOf(12, 10, 8, 6)) assertNotNull("reply $i", MdCache.peekDoc("ahead reply $i with **words**"))
        for (i in listOf(4, 2)) assertNull("reply $i", MdCache.peekDoc("ahead reply $i with **words**"))
        val read = MdCache.peekDoc("ahead reply 12 with **words**")
        assertSame("the row draws that very parse", read, MdCache.doc("ahead reply 12 with **words**"))
    }

    @Test fun anAgentsRepliesComeNewestFirst() {
        MarkdownAhead.replies(sequenceOf("agent newest", "", "agent second", "agent third", "agent fourth", "agent fifth"))
        assertNotNull(MdCache.peekDoc("agent newest"))
        assertNotNull(MdCache.peekDoc("agent fourth"))
        assertNull(MdCache.peekDoc("agent fifth"))
    }

    @Test fun aReplyTooLongForOneRowIsReadAtItsFoot() {
        val text = (1..900).joinToString("\n\n") { "Paragraph $it of a very long reply, long enough to be cut into rows." }
        val rows = LongText.rows(text)!!
        MarkdownAhead.replies(sequenceOf(text))
        assertNotNull(MdCache.peekDoc(MdCache.blocks(rows.last()).last().text))
        assertNull(MdCache.peekDoc(MdCache.blocks(rows.first()).first().text))
    }
}
